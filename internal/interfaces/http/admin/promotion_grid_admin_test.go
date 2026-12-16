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

type fakePromotionGrid struct {
	rows     []promotion.Promotion
	total    int
	filter   *promotion.GridFilter
	err      error
	countErr error
}

func (f *fakePromotionGrid) ListPromotionGrid(_ context.Context, filter promotion.GridFilter) ([]promotion.Promotion, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakePromotionGrid) CountPromotionGrid(_ context.Context, _ promotion.GridFilter) (int, error) {
	return f.total, f.countErr
}

func newPromotionGridMux(t *testing.T, grid *fakePromotionGrid, writer *fakeActiveWriter) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	auditor, audits := newRecordingAuditor()
	h := admin.NewPromotionAdminHandlerWithAuditor(&mockPromotionAdminRepo{}, auditor).WithGrid(grid, adminapp.NewPromotionBatch(writer))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/promotions", h.List())
	mux.HandleFunc("POST /api/v1/admin/promotions/batch", h.Batch())
	return mux, audits
}

type fakeActiveWriter struct {
	ids    []string
	active bool
	err    error
}

func (f *fakeActiveWriter) SetPromotionsActive(_ context.Context, ids []string, active bool) error {
	f.ids, f.active = ids, active
	return f.err
}

// PR-1918e: the grid list takes name, active, window and sort and carries a
// total.
func TestPromotionAdminHandler_GridList(t *testing.T) {
	p, err := promotion.NewPromotion("11111111-1111-4111-8111-111111111111", "Summer", promotion.TypeCart)
	if err != nil {
		t.Fatal(err)
	}
	p.Conditions, p.Actions = []byte(`{"type":"always"}`), []byte(`{"type":"fixed","amount":500}`)
	grid := &fakePromotionGrid{total: 41, rows: []promotion.Promotion{p}}
	mux, _ := newPromotionGridMux(t, grid, &fakeActiveWriter{})
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/promotions"+q, nil))
		return rec
	}

	before := time.Now().UTC()
	rec := get("?offset=20&limit=50&name=+Sum+&active=false&window=scheduled&sort=-start_at")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	f := grid.filter
	if f == nil || f.Name != "Sum" || f.Active == nil || *f.Active || f.Window != promotion.WindowScheduled || f.Sort != promotion.SortStartAt || !f.Desc ||
		f.Offset != 20 || f.Limit != 50 || f.Now.Before(before) || f.Now.After(time.Now().UTC()) || f.Now.Location() != time.UTC {
		t.Fatalf("filter = %+v", f)
	}
	var body struct {
		Data struct {
			Promotions []map[string]interface{} `json:"promotions"`
			Total      int                      `json:"total"`
			Offset     int                      `json:"offset"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || len(body.Data.Promotions) != 1 || body.Data.Promotions[0]["name"] != "Summer" || body.Data.Promotions[0]["active"] != true {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if rec := get("?active=true"); rec.Code != http.StatusOK || grid.filter.Active == nil || !*grid.filter.Active {
		t.Fatalf("active=true: %d %+v", rec.Code, grid.filter)
	}
	for _, w := range []string{"current", "expired"} {
		if rec := get("?window=" + w); rec.Code != http.StatusOK || string(grid.filter.Window) != w {
			t.Fatalf("window=%s: %d", w, rec.Code)
		}
	}
	if rec := get(""); rec.Code != http.StatusOK || grid.filter.Active != nil || grid.filter.Window != "" || grid.filter.Sort != promotion.SortCreatedAt || !grid.filter.Desc || grid.filter.Name != "" || grid.filter.Limit != 20 {
		t.Fatalf("defaults: %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"sort=priority", "active=yes", "window=past", "name=" + strings.Repeat("é", 201)} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if rec := get("?name=" + strings.Repeat("é", 200)); rec.Code != http.StatusOK {
		t.Fatalf("200 characters: %d", rec.Code)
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

// PR-1918e: batch activate / deactivate, all or nothing, one audit entry.
func TestPromotionAdminHandler_Batch(t *testing.T) {
	const id1 = "11111111-1111-4111-8111-111111111111"
	writer := &fakeActiveWriter{}
	mux, audits := newPromotionGridMux(t, &fakePromotionGrid{}, writer)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/promotions/batch", bytes.NewBufferString(body))
		req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"promotion_ids":["` + strings.ToUpper(id1) + `"],"action":"deactivate"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":1`) || !strings.Contains(rec.Body.String(), id1) || writer.active || len(writer.ids) != 1 || writer.ids[0] != id1 {
		t.Fatalf("deactivate: %d %s %+v", rec.Code, rec.Body.String(), writer)
	}
	last := audits.inserted[len(audits.inserted)-1]
	if last.Action != string(adminapp.AuditPromotionBatch) || last.Result != "success" || last.Metadata["action"] != "deactivate" || last.Metadata["count"] != 1 || last.StoreID != "store-eu" {
		t.Fatalf("audit = %+v", last)
	}
	if ids, _ := last.Metadata["promotion_ids"].([]string); len(ids) != 1 || ids[0] != id1 {
		t.Fatalf("audit ids = %#v", last.Metadata["promotion_ids"])
	}

	rec = post(`{"promotion_ids":["nope"],"action":"activate"}`)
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
	if rec.Code != http.StatusUnprocessableEntity || len(refusal.Error.Details.Rows) != 1 || refusal.Error.Details.Rows[0]["promotion_id"] != "nope" || refusal.Error.Details.Rows[0]["message"] != "invalid promotion id" {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
	}
	last = audits.inserted[len(audits.inserted)-1]
	if bad, _ := last.Metadata["refused_promotion_ids"].([]string); last.Result != "error" || len(bad) != 1 || bad[0] != "nope" {
		t.Fatalf("refusal audit = %+v", last)
	}

	for _, body := range []string{`{`, `{"promotion_ids":["` + id1 + `"],"action":"activate","x":1}`, `{"promotion_ids":["` + id1 + `"],"action":"delete"}`} {
		n := len(audits.inserted)
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", body, rec.Code)
		}
		if len(audits.inserted) != n+1 || audits.inserted[n].Result != "error" {
			t.Fatalf("%s: not audited", body)
		}
	}

	writer.err = errors.New("db down")
	if rec := post(`{"promotion_ids":["` + id1 + `"],"action":"activate"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("writer error: %d", rec.Code)
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("writer error audit = %+v", last)
	}
}

func TestPromotionAdminHandler_WithGridNil(t *testing.T) {
	for name, fn := range map[string]func(){
		"grid": func() {
			admin.NewPromotionAdminHandler(&mockPromotionAdminRepo{}).WithGrid(nil, adminapp.NewPromotionBatch(&fakeActiveWriter{}))
		},
		"batch": func() { admin.NewPromotionAdminHandler(&mockPromotionAdminRepo{}).WithGrid(&fakePromotionGrid{}, nil) },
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
