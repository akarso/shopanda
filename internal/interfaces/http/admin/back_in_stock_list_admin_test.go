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

	refuse       []inventory.BackInStockRowError
	unsubscribed []string
	at           time.Time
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

func (s *stubBackInStockLister) CountBackInStock(_ context.Context, _ inventory.BackInStockListFilter) (int, error) {
	return len(s.rows), s.err
}

func (s *stubBackInStockLister) UnsubscribeBackInStockBatch(_ context.Context, ids []string, at time.Time) error {
	if len(s.refuse) > 0 {
		return &inventory.BackInStockRefusedError{Rows: s.refuse}
	}
	s.unsubscribed, s.at = ids, at
	return nil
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
	h := admin.NewBackInStockAdminHandler(lister, adminapp.NewBackInStockUnsubscribe(lister), adminapp.NewAuditor(sink))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/back-in-stock", h.List())
	mux.Handle("GET /api/v1/admin/back-in-stock/export", h.Export())
	mux.Handle("POST /api/v1/admin/back-in-stock/export", h.Export())
	mux.Handle("POST /api/v1/admin/back-in-stock/unsubscribe", h.Unsubscribe())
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
	if fmt.Sprint(entry.context["action"]) != "back_in_stock.read" || entry.context["detail_email_filter"] != true || entry.context["detail_customer_filter"] != false || entry.context["detail_count"] != 1 {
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
	for _, q := range []string{"status=gone", "product_id=nope", "email=" + strings.Repeat("a", 255),
		"customer=" + strings.Repeat("é", 101), "product=" + strings.Repeat("x", 101), "sort=email", "sort=-"} {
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

func bisPost(mux http.Handler, url, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, testhelper.AdminRequest(httptest.NewRequest("POST", url, strings.NewReader(body)), "admin-1"))
	return rec
}

const (
	bisSignupA = "7a1c2d3e-4a5b-4c6d-8e9f-0a1b2c3d4e5f"
	bisSignupB = "8b1c2d3e-4a5b-4c6d-8e9f-0a1b2c3d4e5f"
)

// PR-1918c2: email, customer and product search, sort, a total and the
// account name; the audit names neither the address nor the customer.
func TestBackInStockAdmin_GridList(t *testing.T) {
	row := bisAdminRow()
	row.CustomerName = "Ala Nowak"
	lister := &stubBackInStockLister{rows: []inventory.BackInStockListRow{row, bisAdminRow()}}
	sink := &auditSink{}
	rec := bisGet(bisMux(lister, sink), "/api/v1/admin/back-in-stock?email=Ala%40ex&customer=+Nowak+&product=+SKU-1+&sort=created_at&limit=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	want := inventory.BackInStockListFilter{Email: "ala@ex", Customer: "Nowak", Product: "SKU-1", Oldest: true, Limit: 1}
	if f := lister.calls[0]; f.Email != want.Email || f.Customer != want.Customer || f.Product != want.Product || !f.Oldest || f.Limit != 1 {
		t.Errorf("filter = %+v", f)
	}
	if !strings.Contains(rec.Body.String(), `"total":2`) || !strings.Contains(rec.Body.String(), `"customer_name":"Ala Nowak"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	entry := sink.Last(t)
	if entry.context["detail_customer_filter"] != true || entry.context["detail_product"] != "SKU-1" || entry.context["detail_sort"] != "created_at" {
		t.Errorf("audit = %v", entry.context)
	}
	joined := strings.ToLower(strings.Join(auditValues(entry.context), " "))
	if strings.Contains(joined, "ala@ex") || strings.Contains(joined, "nowak") {
		t.Error("the audit log must not hold the searched address or name")
	}

	rec = bisGet(bisMux(lister, &auditSink{}), "/api/v1/admin/back-in-stock?sort=-created_at")
	if rec.Code != http.StatusOK || lister.calls[len(lister.calls)-1].Oldest {
		t.Errorf("-created_at: %d %+v", rec.Code, lister.calls[len(lister.calls)-1])
	}
}

// PR-1918c2: POST export writes only the selected sign-ups.
func TestBackInStockAdmin_ExportSelected(t *testing.T) {
	lister := &stubBackInStockLister{rows: []inventory.BackInStockListRow{bisAdminRow()}}
	sink := &auditSink{}
	rec := bisPost(bisMux(lister, sink), "/api/v1/admin/back-in-stock/export", `{"signup_ids":["`+strings.ToUpper(bisSignupA)+`","`+bisSignupB+`"]}`)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if f := lister.calls[0]; len(f.IDs) != 2 || f.IDs[0] != bisSignupA || f.Email != "" {
		t.Errorf("filter = %+v", f)
	}
	if entry := sink.Last(t); entry.context["detail_selected"] != 2 || entry.context["detail_count"] != 1 {
		t.Errorf("audit = %v", entry.context)
	}
	for name, body := range map[string]string{
		"empty":   `{"signup_ids":[]}`,
		"bad id":  `{"signup_ids":["nope"]}`,
		"twice":   `{"signup_ids":["` + bisSignupA + `","` + bisSignupA + `"]}`,
		"unknown": `{"signup_ids":["` + bisSignupA + `"],"email":"x"}`,
	} {
		lister.calls = nil
		rec := bisPost(bisMux(lister, &auditSink{}), "/api/v1/admin/back-in-stock/export", body)
		if rec.Code != http.StatusUnprocessableEntity || len(lister.calls) != 0 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	rec = bisPost(bisMux(lister, &auditSink{}), "/api/v1/admin/back-in-stock/export", `{"signup_ids":["nope"]}`)
	if !strings.Contains(rec.Body.String(), "nope: invalid sign-up id") {
		t.Errorf("bad id message: %s", rec.Body.String())
	}
}

// PR-1918c2: batch unsubscribe, all or nothing; refused rows; one audit
// entry with ids and no addresses.
func TestBackInStockAdmin_Unsubscribe(t *testing.T) {
	lister := &stubBackInStockLister{}
	sink := &auditSink{}
	mux := bisMux(lister, sink)
	rec := bisPost(mux, "/api/v1/admin/back-in-stock/unsubscribe", `{"signup_ids":["`+strings.ToUpper(bisSignupA)+`","`+bisSignupB+`"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unsubscribed":2`) ||
		!strings.Contains(rec.Body.String(), `"signup_ids":["`+bisSignupA+`","`+bisSignupB+`"]`) {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(lister.unsubscribed) != 2 || lister.unsubscribed[0] != bisSignupA || lister.at.IsZero() || lister.at.Location() != time.UTC {
		t.Errorf("written %v at %v", lister.unsubscribed, lister.at)
	}
	entry := sink.Last(t)
	if fmt.Sprint(entry.context["action"]) != "back_in_stock.unsubscribe" || entry.context["result"] != "success" || entry.context["detail_count"] != 2 {
		t.Errorf("audit = %v", entry.context)
	}
	if ids, _ := entry.context["detail_signup_ids"].([]string); len(ids) != 2 {
		t.Errorf("audit ids = %v", entry.context)
	}

	for name, body := range map[string]string{
		"empty":    `{"signup_ids":[]}`,
		"unknown":  `{"signup_ids":["` + bisSignupA + `"],"status":"pending"}`,
		"not json": `nope`,
	} {
		if rec := bisPost(mux, "/api/v1/admin/back-in-stock/unsubscribe", body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	rec = bisPost(mux, "/api/v1/admin/back-in-stock/unsubscribe", `{"signup_ids":["nope","`+bisSignupA+`","`+bisSignupA+`"]}`)
	if rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), `"rows":[{"message":"invalid sign-up id","signup_id":"nope"},{"message":"sign-up listed twice","signup_id":"`+bisSignupA+`"}]`) {
		t.Errorf("bad ids: %s", rec.Body.String())
	}

	lister.refuse = []inventory.BackInStockRowError{{SignupID: bisSignupB, Message: "sign-up not found"}}
	rec = bisPost(mux, "/api/v1/admin/back-in-stock/unsubscribe", `{"signup_ids":["`+bisSignupB+`"]}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "1 sign-up could not be unsubscribed; nothing was changed") {
		t.Fatalf("refusal: %d %s", rec.Code, rec.Body.String())
	}
	entry = sink.Last(t)
	if ids, _ := entry.context["detail_refused_signup_ids"].([]string); entry.context["result"] != "error" || len(ids) != 1 || ids[0] != bisSignupB {
		t.Errorf("refusal audit = %v", entry.context)
	}
}
