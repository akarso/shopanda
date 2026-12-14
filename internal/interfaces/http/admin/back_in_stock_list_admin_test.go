package admin_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

type stubBackInStockLister struct {
	rows  []inventory.BackInStockListRow
	calls []inventory.BackInStockListFilter
	err   error
}

func (s *stubBackInStockLister) ListBackInStock(_ context.Context, f inventory.BackInStockListFilter) ([]inventory.BackInStockListRow, error) {
	s.calls = append(s.calls, f)
	if s.err != nil {
		return nil, s.err
	}
	if f.Offset >= len(s.rows) {
		return nil, nil
	}
	end := f.Offset + f.Limit
	if end > len(s.rows) {
		end = len(s.rows)
	}
	return s.rows[f.Offset:end], nil
}

const bisProductID = "6f1c2d3e-4a5b-4c6d-8e9f-0a1b2c3d4e5f"

func bisAdminRow() inventory.BackInStockListRow {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return inventory.BackInStockListRow{
		BackInStockSubscription: inventory.BackInStockSubscription{
			ID: "s1", ProductID: bisProductID, Email: "ala@example.test", CustomerID: "c1",
			Status: inventory.SubscriptionConfirmed, ConsentText: "Email me", CreatedAt: created, ConfirmedAt: &created,
		},
		ProductName: "Boot", ProductSlug: "boot",
	}
}

func bisMux(lister *stubBackInStockLister, sink *auditSink) http.Handler {
	h := admin.NewBackInStockAdminHandler(lister, adminapp.NewAuditor(sink))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/back-in-stock", h.List())
	mux.Handle("GET /api/v1/admin/back-in-stock/export", h.Export())
	return mux
}

func bisGet(mux http.Handler, url string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, testhelper.AdminRequest(httptest.NewRequest("GET", url, nil), "admin-1"))
	return rec
}

// PR-2114: staff list sign-ups with filters, paged.
func TestBackInStockAdmin_List(t *testing.T) {
	lister := &stubBackInStockLister{rows: []inventory.BackInStockListRow{bisAdminRow()}}
	sink := &auditSink{}
	rec := bisGet(bisMux(lister, sink), "/api/v1/admin/back-in-stock?status=confirmed&email=+Ala@Example.TEST+&product_id="+bisProductID+"&offset=0&limit=21")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	f := lister.calls[0]
	if f.Status != inventory.SubscriptionConfirmed || f.Email != "ala@example.test" || f.ProductID != bisProductID || f.Limit != 21 {
		t.Errorf("filter = %+v", f)
	}
	var body struct {
		Data struct {
			Signups []map[string]interface{} `json:"signups"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Signups) != 1 {
		t.Fatalf("signups = %v", body.Data.Signups)
	}
	got := body.Data.Signups[0]
	for k, want := range map[string]interface{}{
		"id": "s1", "email": "ala@example.test", "customer_id": "c1", "status": "confirmed",
		"product_id": bisProductID, "product_name": "Boot", "product_slug": "boot",
		"created_at": "2026-12-01T10:00:00Z", "confirmed_at": "2026-12-01T10:00:00Z", "notified_at": nil,
		"consent_text": "Email me",
	} {
		if got[k] != want {
			t.Errorf("%s = %v, want %v", k, got[k], want)
		}
	}
	entry := sink.Last(t)
	if fmt.Sprint(entry.context["action"]) != "back_in_stock.read" || entry.context["detail_email_filter"] != true || entry.context["detail_count"] != 1 {
		t.Errorf("audit = %v", entry.context)
	}
	if strings.Contains(strings.ToLower(strings.Join(auditValues(entry.context), " ")), "ala@example.test") {
		t.Error("the audit log must not hold the searched address")
	}
}

func auditValues(m map[string]interface{}) []string {
	var out []string
	for _, v := range m {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestBackInStockAdmin_BadFilters(t *testing.T) {
	for _, q := range []string{"status=gone", "product_id=nope", "email=" + strings.Repeat("a", 255)} {
		lister := &stubBackInStockLister{}
		for _, path := range []string{"/api/v1/admin/back-in-stock?", "/api/v1/admin/back-in-stock/export?"} {
			rec := bisGet(bisMux(lister, &auditSink{}), path+q)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s%s: status = %d, want 422", path, q, rec.Code)
			}
		}
		if len(lister.calls) != 0 {
			t.Errorf("%s: lister called", q)
		}
	}
}

func TestBackInStockAdmin_ListError(t *testing.T) {
	sink := &auditSink{}
	rec := bisGet(bisMux(&stubBackInStockLister{err: errors.New("db down")}, sink), "/api/v1/admin/back-in-stock")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "db down") {
		t.Error("internal error text leaked")
	}
	if sink.Last(t).context["result"] != "error" {
		t.Error("error not audited")
	}
}

func TestBackInStockAdmin_Export(t *testing.T) {
	lister := &stubBackInStockLister{rows: []inventory.BackInStockListRow{bisAdminRow()}}
	sink := &auditSink{}
	rec := bisGet(bisMux(lister, sink), "/api/v1/admin/back-in-stock/export?email=ala@example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("content-type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="back-in-stock-signups.csv"`) {
		t.Errorf("content-disposition = %q", cd)
	}
	records, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(records) != 2 || records[1][2] != "ala@example.test" {
		t.Fatalf("csv = %v err=%v", records, err)
	}
	if lister.calls[0].Email != "ala@example.test" {
		t.Errorf("filter = %+v", lister.calls[0])
	}
	entry := sink.Last(t)
	if fmt.Sprint(entry.context["action"]) != "back_in_stock.export" || entry.context["detail_count"] != 1 {
		t.Errorf("audit = %v", entry.context)
	}
}

func TestBackInStockAdmin_ExportError(t *testing.T) {
	sink := &auditSink{}
	rec := bisGet(bisMux(&stubBackInStockLister{err: errors.New("db down")}, sink), "/api/v1/admin/back-in-stock/export")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Error("a failed export must not be sent as a CSV file")
	}
	if sink.Last(t).context["result"] != "error" {
		t.Error("error not audited")
	}
}
