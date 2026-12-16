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
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type fakeOrderGrid struct {
	rows     []order.GridRow
	total    int
	filter   *order.GridFilter
	err      error
	countErr error
}

func (f *fakeOrderGrid) ListOrderGrid(_ context.Context, filter order.GridFilter) ([]order.GridRow, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakeOrderGrid) CountOrderGrid(_ context.Context, _ order.GridFilter) (int, error) {
	return f.total, f.countErr
}

func newOrderGridMux(t *testing.T, grid *fakeOrderGrid) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	auditor, audits := newRecordingAuditor()
	h := admin.NewOrderAdminHandlerWithAuditor(newStubOrderRepo(), auditor, nil).WithGrid(grid)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/orders", h.List())
	return mux, audits
}

func gridOrderRow(t *testing.T) order.GridRow {
	t.Helper()
	price, err := shared.NewMoney(1250, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	item, err := order.NewItem("v1", "SKU-1", "Mug", 2, price)
	if err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("11111111-1111-4111-8111-111111111111", "c1", "guest@example.test", "EUR", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	o.CreatedAt, o.UpdatedAt = fixedTime, fixedTime
	return order.GridRow{Order: o, CustomerName: "Ala Nowak", CustomerEmail: "ala@example.test", PaymentStatus: "completed"}
}

// PR-1918d: the grid list takes order, customer, status, payment status and
// sort, carries a total, the customer and payment; the audit never holds
// the searched customer.
func TestOrderAdminHandler_GridList(t *testing.T) {
	grid := &fakeOrderGrid{total: 41, rows: []order.GridRow{gridOrderRow(t)}}
	mux, audits := newOrderGridMux(t, grid)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders?offset=20&limit=50&order=+1111+&customer=Ala%40ex&status=paid&payment_status=refunded&sort=-total", nil)
	req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := order.GridFilter{Order: "1111", Customer: "Ala@ex", Status: order.OrderStatusPaid, PaymentStatus: "refunded", Sort: order.SortTotal, Desc: true, Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Orders []map[string]interface{} `json:"orders"`
			Total  int                      `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || len(body.Data.Orders) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	got := body.Data.Orders[0]
	if got["customer_name"] != "Ala Nowak" || got["customer_email"] != "ala@example.test" || got["payment_status"] != "completed" ||
		got["id"] != "11111111-1111-4111-8111-111111111111" || got["grand_total"] != float64(2500) {
		t.Fatalf("row = %+v", got)
	}
	if len(audits.inserted) != 1 {
		t.Fatalf("audit = %+v", audits.inserted)
	}
	md := audits.inserted[0].Metadata
	if audits.inserted[0].Action != string(adminapp.AuditOrderList) || md["customer_filter"] != true || md["order"] != "1111" ||
		md["status"] != "paid" || md["payment_status"] != "refunded" || md["sort"] != "-total" || md["count"] != 1 || audits.inserted[0].StoreID != "store-eu" {
		t.Fatalf("audit details = %+v", md)
	}
	for _, v := range md {
		if s, ok := v.(string); ok && strings.Contains(strings.ToLower(s), "ala@") {
			t.Fatal("the audit log must not hold the searched customer")
		}
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders", nil))
	if rec.Code != http.StatusOK || grid.filter.Sort != order.SortCreatedAt || !grid.filter.Desc || grid.filter.Limit != 20 || grid.filter.Status != "" {
		t.Fatalf("defaults (newest first): %d %+v", rec.Code, grid.filter)
	}
	if md := audits.inserted[1].Metadata; md["customer_filter"] != false {
		t.Fatalf("no customer filter: %+v", md)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders?status=pending", nil))
	if rec.Code != http.StatusOK || grid.filter.Status != order.OrderStatusPending {
		t.Fatalf("status=pending: %d %+v", rec.Code, grid.filter)
	}

	before := len(audits.inserted)
	for _, q := range []string{"sort=email", "sort=-", "status=shipped", "payment_status=paid",
		"order=" + strings.Repeat("x", 255), "customer=" + strings.Repeat("é", 255)} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders?"+q, nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if n := len(audits.inserted) - before; n != 6 || audits.inserted[before].Result != "error" {
		t.Fatalf("a refused filter is audited as an error: %d new entries", n)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders?customer="+strings.Repeat("é", 254), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("254 characters: %d", rec.Code)
	}

	grid.err = errors.New("db down")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("error: %d %s", rec.Code, rec.Body.String())
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("error audit = %+v", last)
	}

	grid.err, grid.countErr = nil, errors.New("count down")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/orders", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("count error: %d %s", rec.Code, rec.Body.String())
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.ErrorMessage != "count down" {
		t.Fatalf("count error audit = %+v", last)
	}
}
