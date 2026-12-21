package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

const (
	gridCustomerA = "11111111-1111-4111-8111-111111111111"
	gridCustomerB = "22222222-2222-4222-8222-222222222222"
)

type fakeCustomerGrid struct {
	items   []customer.Customer
	total   int
	filter  *customer.CustomerGridFilter
	ids     []string
	changes customer.CustomerBatchChanges
	result  customer.CustomerBatchResult
	refuse  []customer.CustomerBatchRowError
}

func (f *fakeCustomerGrid) ListCustomerGrid(_ context.Context, filter customer.CustomerGridFilter) ([]customer.Customer, error) {
	f.filter = &filter
	return f.items, nil
}

func (f *fakeCustomerGrid) CountCustomerGrid(_ context.Context, _ customer.CustomerGridFilter) (int, error) {
	return f.total, nil
}

func (f *fakeCustomerGrid) WriteCustomerBatch(_ context.Context, ids []string, changes customer.CustomerBatchChanges) (customer.CustomerBatchResult, error) {
	if len(f.refuse) > 0 {
		return customer.CustomerBatchResult{}, &customer.CustomerBatchRefusedError{Rows: f.refuse}
	}
	f.ids, f.changes = ids, changes
	return f.result, nil
}

func newCustomerGridMux(grid *fakeCustomerGrid) (*http.ServeMux, *recordingAuditLogRepo) {
	auditor, audits := newRecordingAuditor()
	h := admin.NewCustomerAdminHandlerWithAuditor(&mockAdminCustomerRepo{}, auditor).
		WithGrid(grid, adminapp.NewCustomerBatch(grid))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/customers", h.List())
	mux.HandleFunc("POST /api/v1/admin/customers/batch", h.Batch())
	return mux, audits
}

// PR-1997b: the grid list takes name, email and sort, and carries a total.
func TestCustomerAdminHandler_GridList(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	grid := &fakeCustomerGrid{total: 41, items: []customer.Customer{{ID: "c1", Email: "ada@example.com", Role: customer.RoleCustomer, Status: customer.StatusDisabled, CreatedAt: now, UpdatedAt: now}}}
	mux, audits := newCustomerGridMux(grid)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/customers?offset=20&limit=50&name=%20ada%20&email=example&sort=email_verified_at", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := customer.CustomerGridFilter{Name: "ada", Email: "example", Sort: customer.SortEmailVerifiedAt, Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Customers []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"customers"`
			Total int `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || len(body.Data.Customers) != 1 || body.Data.Customers[0].Status != "disabled" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != string(adminapp.AuditCustomerRead) || audits.inserted[0].Metadata["name"] != "ada" {
		t.Fatalf("audit = %+v", audits.inserted)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/customers", nil))
	if rec.Code != http.StatusOK || grid.filter.Sort != customer.SortCreatedAt || !grid.filter.Desc || grid.filter.Limit != 20 {
		t.Fatalf("defaults (newest first): %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"sort=email", "sort=-", "name=" + strings.Repeat("x", 101), "email=" + strings.Repeat("x", 101)} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/customers?"+q, nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.12s: status = %d, want 422", q, rec.Code)
		}
	}
}

// PR-1997b: one batch call; refusals name the customers; one audit entry.
func TestCustomerAdminHandler_Batch(t *testing.T) {
	grid := &fakeCustomerGrid{result: customer.CustomerBatchResult{Changed: []string{gridCustomerA}, Unchanged: []string{gridCustomerB}}}
	mux, audits := newCustomerGridMux(grid)
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/customers/batch", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"customer_ids":["` + gridCustomerA + `","` + gridCustomerB + `"],"changes":{"status":"disabled","email_verified":false}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":1`) || !strings.Contains(rec.Body.String(), `"unchanged":1`) ||
		!strings.Contains(rec.Body.String(), `"changed_customer_ids":["`+gridCustomerA+`"]`) {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(grid.ids) != 2 || grid.changes.Status == nil || *grid.changes.Status != customer.StatusDisabled ||
		grid.changes.EmailVerified == nil || *grid.changes.EmailVerified {
		t.Fatalf("written %+v %+v", grid.ids, grid.changes)
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != "customer.batch_update" || audits.inserted[0].Result != "success" {
		t.Fatalf("audit = %+v", audits.inserted)
	}
	md := audits.inserted[0].Metadata
	if md["status"] != "disabled" || md["email_verified"] != false || md["count"] != 2 || md["unchanged"] != 1 {
		t.Fatalf("audit details = %+v", md)
	}
	if f, _ := md["fields"].([]string); strings.Join(f, ",") != "status,email_verified" {
		t.Fatalf("audit fields = %+v", md["fields"])
	}

	grid.result = customer.CustomerBatchResult{Unchanged: []string{gridCustomerA}}
	rec = post(`{"customer_ids":["` + gridCustomerA + `"],"changes":{"email_verified":true}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed_customer_ids":[]`) || grid.changes.Status != nil {
		t.Fatalf("all unchanged: %d %s", rec.Code, rec.Body.String())
	}

	for name, body := range map[string]string{
		"no change":     `{"customer_ids":["` + gridCustomerA + `"],"changes":{}}`,
		"bad status":    `{"customer_ids":["` + gridCustomerA + `"],"changes":{"status":"gone"}}`,
		"unknown field": `{"customer_ids":["` + gridCustomerA + `"],"changes":{"status":"active","role":"admin"}}`,
		"empty":         `{"customer_ids":[],"changes":{"status":"active"}}`,
	} {
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	audits.inserted = nil
	grid.refuse = []customer.CustomerBatchRowError{{CustomerID: gridCustomerB, Message: "admin accounts are changed under Admin users"}}
	rec = post(`{"customer_ids":["` + gridCustomerA + `","` + gridCustomerB + `"],"changes":{"status":"active"}}`)
	if rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), `"rows":[{"customer_id":"`+gridCustomerB+`","message":"admin accounts are changed under Admin users"}]`) {
		t.Fatalf("refusal: %d %s", rec.Code, rec.Body.String())
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Result != "error" {
		t.Fatalf("refusal audit = %+v", audits.inserted)
	}
	if ids, _ := audits.inserted[0].Metadata["refused_customer_ids"].([]string); len(ids) != 1 || ids[0] != gridCustomerB {
		t.Fatalf("refused ids = %+v", audits.inserted[0].Metadata)
	}
}
