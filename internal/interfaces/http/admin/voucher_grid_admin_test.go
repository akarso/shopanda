package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	voucherapp "github.com/akarso/shopanda/internal/application/voucher"
	"github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type fakeVoucherGrid struct {
	rows     []voucher.GridRow
	total    int
	filter   *voucher.GridFilter
	err      error
	countErr error
}

func (f *fakeVoucherGrid) ListVoucherGrid(_ context.Context, filter voucher.GridFilter) ([]voucher.GridRow, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakeVoucherGrid) CountVoucherGrid(_ context.Context, _ voucher.GridFilter) (int, error) {
	return f.total, f.countErr
}

// registerVoucherRepo serves only List (the order_id / customer_id path);
// any other call panics through the nil embedded interface.
type registerVoucherRepo struct {
	voucher.Repository
	filter *voucher.ListFilter
}

func (r *registerVoucherRepo) List(_ context.Context, f voucher.ListFilter) ([]voucher.Voucher, error) {
	r.filter = &f
	return nil, nil
}

// PR-1918e3: the grid list takes code, email, status and sort, carries a
// total and the buyer's email; order_id and customer_id keep the register
// list; nothing is audited.
func TestVoucherAdminHandler_GridList(t *testing.T) {
	issued := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	row := voucher.GridRow{
		Voucher: voucher.Voucher{ID: "11111111-1111-4111-8111-111111111111", Code: "ABCDEFGHJKMN", OrderID: "22222222-2222-4222-8222-222222222222",
			MaxRedemptions: 5, RedeemedCount: 2, IssuedAt: issued, CreatedAt: issued},
		Email: "ala@example.test",
	}
	grid := &fakeVoucherGrid{total: 41, rows: []voucher.GridRow{row}}
	register := &registerVoucherRepo{}
	auditor, audits := newRecordingAuditor()
	h := admin.NewVoucherAdminHandler(voucherapp.NewService(register, event.NewBus(logger.New("error")), nil), auditor).WithGrid(grid)
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/vouchers"+q, nil))
		return rec
	}

	rec := get("?offset=20&limit=50&code=+abcd-ef+&email=+Ala%40+&status=partially_redeemed&sort=-balance")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	f := grid.filter
	if f == nil || f.Code != "abcd-ef" || f.Email != "Ala@" || f.Status != voucher.StatusPartiallyRedeemed || f.Sort != voucher.SortBalance || !f.Desc || f.Offset != 20 || f.Limit != 50 {
		t.Fatalf("filter = %+v", f)
	}
	var body struct {
		Data struct {
			Vouchers []map[string]interface{} `json:"vouchers"`
			Total    int                      `json:"total"`
			Offset   int                      `json:"offset"`
			Limit    int                      `json:"limit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || body.Data.Limit != 50 || len(body.Data.Vouchers) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	v := body.Data.Vouchers[0]
	if v["code"] != "ABCD-EFGH-JKMN" || v["email"] != "ala@example.test" || v["status"] != voucher.StatusPartiallyRedeemed || v["redeemed_count"] != float64(2) ||
		v["max_redemptions"] != float64(5) || v["order_id"] != row.OrderID || v["issued_at"] != "2026-03-01T10:00:00Z" {
		t.Fatalf("voucher = %v", v)
	}
	if len(audits.inserted) != 0 {
		t.Fatalf("the list is not audited: %+v", audits.inserted)
	}
	for _, s := range []string{"issued", "redeemed", "void"} {
		if rec := get("?status=" + s); rec.Code != http.StatusOK || grid.filter.Status != s {
			t.Fatalf("status=%s: %d", s, rec.Code)
		}
	}
	if rec := get("?sort=issued_at"); rec.Code != http.StatusOK || grid.filter.Sort != voucher.SortIssuedAt || grid.filter.Desc {
		t.Fatalf("issued_at: %d %+v", rec.Code, grid.filter)
	}
	if rec := get(""); rec.Code != http.StatusOK || grid.filter.Status != "" || grid.filter.Sort != voucher.SortIssuedAt || !grid.filter.Desc ||
		grid.filter.Code != "" || grid.filter.Email != "" || grid.filter.Limit != 20 {
		t.Fatalf("defaults: %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"sort=created_at", "status=used", "code=" + strings.Repeat("A", 255), "email=" + strings.Repeat("a", 255), "limit=abc", "offset=-1"} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if rec := get("?email=" + strings.Repeat("é", 254) + "&code=" + strings.Repeat("é", 254)); rec.Code != http.StatusOK {
		t.Fatalf("254 characters: %d", rec.Code)
	}

	grid.filter = nil
	if rec := get("?order_id=" + row.OrderID + "&status=void"); rec.Code != http.StatusOK || grid.filter != nil || register.filter == nil || register.filter.OrderID != row.OrderID {
		t.Fatalf("order_id keeps the register list: %d %+v %+v", rec.Code, grid.filter, register.filter)
	}
	register.filter = nil
	if rec := get("?customer_id=cust-1"); rec.Code != http.StatusOK || grid.filter != nil || register.filter == nil || register.filter.CustomerID != "cust-1" {
		t.Fatalf("customer_id keeps the register list: %d", rec.Code)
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

func TestVoucherAdminHandler_WithGridNil(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("nil grid: want panic")
		}
	}()
	auditor, _ := newRecordingAuditor()
	admin.NewVoucherAdminHandler(voucherapp.NewService(&registerVoucherRepo{}, nil, nil), auditor).WithGrid(nil)
}
