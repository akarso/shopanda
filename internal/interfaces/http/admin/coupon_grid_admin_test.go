package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type fakeCouponGrid struct {
	rows     []promotion.CouponGridRow
	total    int
	filter   *promotion.CouponGridFilter
	err      error
	countErr error
}

func (f *fakeCouponGrid) ListCouponGrid(_ context.Context, filter promotion.CouponGridFilter) ([]promotion.CouponGridRow, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakeCouponGrid) CountCouponGrid(_ context.Context, _ promotion.CouponGridFilter) (int, error) {
	return f.total, f.countErr
}

type fakeCouponBatchWriter struct {
	ids     []string
	active  bool
	deleted bool
	err     error
}

func (f *fakeCouponBatchWriter) codes(ids []string) []string {
	out := make([]string, len(ids))
	for i := range ids {
		out[i] = "CODE-" + ids[i][:4]
	}
	return out
}

func (f *fakeCouponBatchWriter) SetCouponsActive(_ context.Context, ids []string, active bool) ([]string, error) {
	f.ids, f.active, f.deleted = ids, active, false
	return f.codes(ids), f.err
}

func (f *fakeCouponBatchWriter) DeleteCoupons(_ context.Context, ids []string) ([]string, error) {
	f.ids, f.deleted = ids, true
	return f.codes(ids), f.err
}

func newCouponGridMux(t *testing.T, grid *fakeCouponGrid, writer *fakeCouponBatchWriter) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	auditor, audits := newRecordingAuditor()
	h := admin.NewCouponAdminHandlerWithAuditor(&mockCouponRepo{}, &mockPromotionRepo{}, auditor).WithGrid(grid, adminapp.NewCouponBatch(writer))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/coupons", h.List())
	mux.HandleFunc("POST /api/v1/admin/coupons/batch", h.Batch())
	return mux, audits
}

// PR-1918e2: the grid list takes code, active and sort, carries a total,
// and names each coupon's promotion from the row.
func TestCouponAdminHandler_GridList(t *testing.T) {
	created := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	row := promotion.CouponGridRow{
		Coupon: promotion.Coupon{ID: "11111111-1111-4111-8111-111111111111", Code: "SAVE10", PromotionID: "22222222-2222-4222-8222-222222222222",
			UsageLimit: 100, UsageCount: 7, Active: true, CreatedAt: created, UpdatedAt: created},
		PromotionName: "Spring sale",
	}
	grid := &fakeCouponGrid{total: 41, rows: []promotion.CouponGridRow{row}}
	mux, audits := newCouponGridMux(t, grid, &fakeCouponBatchWriter{})
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/coupons"+q, nil))
		return rec
	}

	rec := get("?offset=20&limit=50&code=+sav+&active=false&sort=-usage_count")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	f := grid.filter
	if f == nil || f.Code != "sav" || f.Active == nil || *f.Active || f.Sort != promotion.CouponSortUses || !f.Desc || f.Offset != 20 || f.Limit != 50 {
		t.Fatalf("filter = %+v", f)
	}
	var body struct {
		Data struct {
			Coupons []map[string]interface{} `json:"coupons"`
			Total   int                      `json:"total"`
			Offset  int                      `json:"offset"`
			Limit   int                      `json:"limit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || body.Data.Limit != 50 || len(body.Data.Coupons) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	c := body.Data.Coupons[0]
	if c["code"] != "SAVE10" || c["promotion_name"] != "Spring sale" || c["promotion_id"] != row.PromotionID || c["usage_count"] != float64(7) ||
		c["usage_limit"] != float64(100) || c["active"] != true || c["created_at"] != "2026-03-01T10:00:00Z" {
		t.Fatalf("coupon = %v", c)
	}
	if len(audits.inserted) != 0 {
		t.Fatalf("the list is not audited: %+v", audits.inserted)
	}
	if rec := get("?active=true&sort=created_at"); rec.Code != http.StatusOK || grid.filter.Active == nil || !*grid.filter.Active || grid.filter.Sort != promotion.CouponSortCreatedAt || grid.filter.Desc {
		t.Fatalf("active=true: %d %+v", rec.Code, grid.filter)
	}
	if rec := get(""); rec.Code != http.StatusOK || grid.filter.Active != nil || grid.filter.Sort != promotion.CouponSortCreatedAt || !grid.filter.Desc || grid.filter.Code != "" || grid.filter.Limit != 20 {
		t.Fatalf("defaults: %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"sort=code", "active=yes", "code=" + strings.Repeat("A", 51)} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if rec := get("?code=" + strings.Repeat("é", 50)); rec.Code != http.StatusOK {
		t.Fatalf("50 characters: %d", rec.Code)
	}
	grid.err = errors.New("db down")
	if rec := get(""); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("error: %d %s", rec.Code, rec.Body.String())
	}
	grid.err, grid.countErr = nil, errors.New("count down")
	if rec := get(""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("count error: %d", rec.Code)
	}
}

// PR-1918e2: batch activate / deactivate / delete, all or nothing, one
// audit entry with the codes.
func TestCouponAdminHandler_Batch(t *testing.T) {
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"
	writer := &fakeCouponBatchWriter{}
	mux, audits := newCouponGridMux(t, &fakeCouponGrid{}, writer)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/coupons/batch", bytes.NewBufferString(body))
		req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"coupon_ids":["` + strings.ToUpper(id1) + `","` + id2 + `"],"action":"delete"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":2`) || !strings.Contains(rec.Body.String(), id1) || !writer.deleted || strings.Join(writer.ids, ",") != id1+","+id2 {
		t.Fatalf("delete: %d %s %+v", rec.Code, rec.Body.String(), writer)
	}
	last := audits.inserted[len(audits.inserted)-1]
	if last.Action != string(adminapp.AuditCouponBatch) || last.Result != "success" || last.Metadata["action"] != "delete" || last.Metadata["count"] != 2 || last.StoreID != "store-eu" {
		t.Fatalf("audit = %+v", last)
	}
	if ids, _ := last.Metadata["coupon_ids"].([]string); strings.Join(ids, ",") != id1+","+id2 {
		t.Fatalf("audit ids = %#v", last.Metadata["coupon_ids"])
	}
	if codes, _ := last.Metadata["codes"].([]string); strings.Join(codes, ",") != "CODE-1111,CODE-2222" {
		t.Fatalf("audit codes = %#v", last.Metadata["codes"])
	}
	if rec := post(`{"coupon_ids":["` + id1 + `"],"action":"deactivate"}`); rec.Code != http.StatusOK || writer.deleted || writer.active {
		t.Fatalf("deactivate: %d %+v", rec.Code, writer)
	}
	if rec := post(`{"coupon_ids":["` + id1 + `"],"action":"activate"}`); rec.Code != http.StatusOK || writer.deleted || !writer.active {
		t.Fatalf("activate: %d %+v", rec.Code, writer)
	}

	rec = post(`{"coupon_ids":["nope"],"action":"activate"}`)
	var refusal struct {
		Error struct {
			Details struct {
				Rows []map[string]string `json:"rows"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refusal); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || len(refusal.Error.Details.Rows) != 1 || refusal.Error.Details.Rows[0]["coupon_id"] != "nope" || refusal.Error.Details.Rows[0]["message"] != "invalid coupon id" {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
	}
	last = audits.inserted[len(audits.inserted)-1]
	if bad, _ := last.Metadata["refused_coupon_ids"].([]string); last.Result != "error" || len(bad) != 1 || bad[0] != "nope" {
		t.Fatalf("refusal audit = %+v", last)
	}

	for _, body := range []string{`{`, `{"coupon_ids":["` + id1 + `"],"action":"activate","x":1}`, `{"coupon_ids":["` + id1 + `"],"action":"archive"}`} {
		n := len(audits.inserted)
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", body, rec.Code)
		}
		if len(audits.inserted) != n+1 || audits.inserted[n].Result != "error" {
			t.Fatalf("%s: not audited", body)
		}
	}

	writer.err = errors.New("db down")
	if rec := post(`{"coupon_ids":["` + id1 + `"],"action":"delete"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("writer error: %d", rec.Code)
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("writer error audit = %+v", last)
	}
}

func TestCouponAdminHandler_WithGridNil(t *testing.T) {
	for name, fn := range map[string]func(){
		"grid": func() {
			admin.NewCouponAdminHandler(&mockCouponRepo{}, &mockPromotionRepo{}).WithGrid(nil, adminapp.NewCouponBatch(&fakeCouponBatchWriter{}))
		},
		"batch": func() {
			admin.NewCouponAdminHandler(&mockCouponRepo{}, &mockPromotionRepo{}).WithGrid(&fakeCouponGrid{}, nil)
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s nil: want panic", name)
				}
			}()
			fn()
		}()
	}
}
