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

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type fakePaymentGrid struct {
	rows     []payment.Payment
	total    int
	filter   *payment.GridFilter
	err      error
	countErr error
}

func (f *fakePaymentGrid) ListPaymentGrid(_ context.Context, filter payment.GridFilter) ([]payment.Payment, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakePaymentGrid) CountPaymentGrid(_ context.Context, _ payment.GridFilter) (int, error) {
	return f.total, f.countErr
}

// PR-1918d3: the grid list takes order, provider_ref, method, status and
// sort and carries a total; order_id still returns that order's payment.
func TestPaymentAdminHandler_GridList(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	pay, err := payment.NewPaymentFromDB("pay-1", "ord-1", payment.MethodStripe, string(payment.StatusCompleted), shared.MustNewMoney(2500, "EUR"), "pi_123", now, now)
	if err != nil {
		t.Fatal(err)
	}
	grid := &fakePaymentGrid{total: 41, rows: []payment.Payment{*pay}}
	auditor, audits := newRecordingAuditor()
	h := admin.NewPaymentAdminHandler(&mockPaymentListRepo{}, auditor).WithGrid(grid)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/payments", h.List())
	get := func(q string, ctx context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/payments"+q, nil)
		if ctx != nil {
			req = req.WithContext(ctx)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	scope := (&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(context.Background())
	rec := get("?offset=20&limit=50&order=+1111+&provider_ref=pi_&method=stripe&status=completed&sort=-amount", scope)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := payment.GridFilter{Order: "1111", ProviderRef: "pi_", Method: "stripe", Status: payment.StatusCompleted, Sort: payment.SortAmount, Desc: true, Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Payments []map[string]interface{} `json:"payments"`
			Total    int                      `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || len(body.Data.Payments) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if got := body.Data.Payments[0]; got["id"] != "pay-1" || got["order_id"] != "ord-1" || got["amount"] != float64(2500) || got["provider_ref"] != "pi_123" || got["method"] != "stripe" {
		t.Fatalf("row = %+v", got)
	}
	md := audits.inserted[0].Metadata
	if len(audits.inserted) != 1 || audits.inserted[0].Action != string(adminapp.AuditPaymentList) || md["order"] != "1111" || md["provider_ref"] != "pi_" ||
		md["method"] != "stripe" || md["status"] != "completed" || md["sort"] != "-amount" || md["count"] != 1 || audits.inserted[0].StoreID != "store-eu" {
		t.Fatalf("audit = %+v", audits.inserted)
	}

	rec = get("", nil)
	if rec.Code != http.StatusOK || grid.filter.Sort != payment.SortCreatedAt || !grid.filter.Desc || grid.filter.Limit != 20 || grid.filter.Status != "" {
		t.Fatalf("defaults (newest first): %d %+v", rec.Code, grid.filter)
	}
	if md := audits.inserted[1].Metadata; md["order"] != nil || md["method"] != nil || md["status"] != nil || md["sort"] != "" {
		t.Fatalf("no filters in the audit: %+v", md)
	}

	grid.filter = nil
	if rec := get("?order_id=ord-1", nil); rec.Code != http.StatusOK || grid.filter != nil {
		t.Fatalf("order_id goes to the order's payment, not the grid: %d %+v", rec.Code, grid.filter)
	}

	before := len(audits.inserted)
	for _, q := range []string{"sort=status", "sort=-", "status=paid", "order=" + strings.Repeat("x", 255), "provider_ref=" + strings.Repeat("é", 255), "method=" + strings.Repeat("m", 255)} {
		if rec := get("?"+q, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if n := len(audits.inserted) - before; n != 6 || audits.inserted[before].Result != "error" {
		t.Fatalf("a refused filter is audited as an error: %d new entries", n)
	}
	if rec := get("?provider_ref="+strings.Repeat("é", 254), nil); rec.Code != http.StatusOK {
		t.Fatalf("254 characters: %d", rec.Code)
	}

	grid.err = errors.New("db down")
	if rec := get("", nil); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("error: %d %s", rec.Code, rec.Body.String())
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("error audit = %+v", last)
	}
	grid.err, grid.countErr = nil, errors.New("count down")
	if rec := get("", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("count error: %d", rec.Code)
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.ErrorMessage != "count down" {
		t.Fatalf("count error audit = %+v", last)
	}
}
