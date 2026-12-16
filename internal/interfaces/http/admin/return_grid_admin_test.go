package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type fakeReturnGrid struct {
	rows     []domainReturns.GridRow
	total    int
	filter   *domainReturns.GridFilter
	err      error
	countErr error
}

func (f *fakeReturnGrid) ListReturnGrid(_ context.Context, filter domainReturns.GridFilter) ([]domainReturns.GridRow, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakeReturnGrid) CountReturnGrid(_ context.Context, _ domainReturns.GridFilter) (int, error) {
	return f.total, f.countErr
}

func gridReturnRow(t *testing.T) domainReturns.GridRow {
	t.Helper()
	item, err := domainReturns.NewItem("v1", "SKU-1", "Mug", 2, shared.MustNewMoney(1250, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	ret, err := domainReturns.NewReturn("22222222-2222-4222-8222-222222222222", "11111111-1111-4111-8111-111111111111", "c1", "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	return domainReturns.GridRow{Return: ret, CustomerEmail: "ala@example.test"}
}

// PR-1918d2: the grid list takes order, customer, status and sort, carries
// a total and the customer's email; the audit never holds the searched
// customer.
func TestReturnAdminHandler_GridList(t *testing.T) {
	grid := &fakeReturnGrid{total: 41, rows: []domainReturns.GridRow{gridReturnRow(t)}}
	auditor, audits := newRecordingAuditor()
	h := admin.NewReturnAdminHandler(returnAdminTestService(t), auditor).WithGrid(grid)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/returns", h.List())
	get := func(q string, ctx context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/returns"+q, nil)
		if ctx != nil {
			req = req.WithContext(ctx)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	scope := (&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(context.Background())
	rec := get("?offset=20&limit=50&order=+1111+&customer=Ala%40ex&status=approved&sort=created_at", scope)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := domainReturns.GridFilter{Order: "1111", Customer: "Ala@ex", Status: domainReturns.StatusApproved, Oldest: true, Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Returns []map[string]interface{} `json:"returns"`
			Total   int                      `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || len(body.Data.Returns) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	got := body.Data.Returns[0]
	if got["customer_email"] != "ala@example.test" || got["id"] != "22222222-2222-4222-8222-222222222222" ||
		got["order_id"] != "11111111-1111-4111-8111-111111111111" || got["total_amount"] == nil || got["status"] != "requested" {
		t.Fatalf("row = %+v", got)
	}
	if len(audits.inserted) != 1 {
		t.Fatalf("audit = %+v", audits.inserted)
	}
	md := audits.inserted[0].Metadata
	if audits.inserted[0].Action != string(adminapp.AuditReturnList) || md["customer_filter"] != true || md["order"] != "1111" ||
		md["status"] != "approved" || md["oldest"] != true || md["count"] != 1 || audits.inserted[0].StoreID != "store-eu" {
		t.Fatalf("audit = %+v", audits.inserted[0])
	}
	for _, v := range md {
		if s, ok := v.(string); ok && strings.Contains(strings.ToLower(s), "ala@") {
			t.Fatal("the audit log must not hold the searched customer")
		}
	}

	rec = get("", nil)
	if rec.Code != http.StatusOK || grid.filter.Oldest || grid.filter.Limit != 20 || grid.filter.Status != "" || grid.filter.Order != "" {
		t.Fatalf("defaults (newest first): %d %+v", rec.Code, grid.filter)
	}
	if md := audits.inserted[1].Metadata; md["customer_filter"] != false || md["oldest"] != false {
		t.Fatalf("no customer filter: %+v", md)
	}
	for _, st := range []string{"requested", "received", "refunded", "rejected", "cancelled"} {
		if rec := get("?status="+st, nil); rec.Code != http.StatusOK || string(grid.filter.Status) != st {
			t.Fatalf("status=%s: %d", st, rec.Code)
		}
	}

	before := len(audits.inserted)
	for _, q := range []string{"sort=status", "sort=-", "status=open", "order=" + strings.Repeat("x", 255), "customer=" + strings.Repeat("é", 255)} {
		if rec := get("?"+q, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if n := len(audits.inserted) - before; n != 5 || audits.inserted[before].Result != "error" {
		t.Fatalf("a refused filter is audited as an error: %d new entries", n)
	}
	if rec := get("?customer="+strings.Repeat("é", 254), nil); rec.Code != http.StatusOK {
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
