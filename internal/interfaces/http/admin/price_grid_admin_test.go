package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type fakePriceGrid struct {
	rows    []pricing.PriceGridRow
	total   int
	filter  *pricing.PriceGridFilter
	written []pricing.PriceBatchRow
	store   string
	refuse  []pricing.PriceBatchRowError
}

func (f *fakePriceGrid) ListPriceGrid(_ context.Context, filter pricing.PriceGridFilter) ([]pricing.PriceGridRow, error) {
	f.filter = &filter
	return f.rows, nil
}

func (f *fakePriceGrid) CountPriceGrid(_ context.Context, _ pricing.PriceGridFilter) (int, error) {
	return f.total, nil
}

func (f *fakePriceGrid) WritePriceBatch(_ context.Context, storeID, _ string, rows []pricing.PriceBatchRow) ([]pricing.WrittenPrice, error) {
	if len(f.refuse) > 0 {
		return nil, &pricing.PriceBatchRefusedError{Rows: f.refuse}
	}
	f.store, f.written = storeID, rows
	out := make([]pricing.WrittenPrice, 0, len(rows))
	for _, r := range rows {
		out = append(out, pricing.WrittenPrice{PriceID: "price-" + r.VariantID[:4], VariantID: r.VariantID, ProductID: "prod-1", Amount: r.Amount})
	}
	return out, nil
}

func newPriceGridMux(grid *fakePriceGrid, bus *event.Bus) (*http.ServeMux, *recordingAuditLogRepo) {
	auditor, audits := newRecordingAuditor()
	h := admin.NewPriceGridAdminHandler(grid, adminapp.NewPriceBatch(grid), auditor, bus)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/prices", h.List())
	mux.HandleFunc("PUT /api/v1/admin/prices/batch", h.SaveBatch())
	return mux, audits
}

func i64(v int64) *int64 { return &v }

const (
	gridVariantA = "6f1c2d3e-4b5a-4c6d-8e7f-0a1b2c3d4e5f"
	gridVariantB = "7a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
)

// PR-1972b: one read per page carries each row's price and scope.
func TestPriceGridAdmin_ListCarriesPriceAndScope(t *testing.T) {
	grid := &fakePriceGrid{total: 42, rows: []pricing.PriceGridRow{
		{VariantID: "v1", ProductID: "p1", SKU: "MUG", ProductName: "Mug", VariantName: "Red", Amount: i64(1299)},
		{VariantID: "v2", ProductID: "p1", SKU: "MUG-B", ProductName: "Mug", GlobalFallback: i64(999)},
		{VariantID: "v3", ProductID: "p2", SKU: "CUP", ProductName: "Cup"},
	}}
	mux, audits := newPriceGridMux(grid, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/prices?offset=20&limit=50&sku=%20mug%20&product=red", nil)
	mux.ServeHTTP(rec, withAdminFullScope(req, "admin-1", "s-1", "pl", "PLN"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := pricing.PriceGridFilter{Currency: "PLN", StoreID: "s-1", SKU: "mug", Product: "red", Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Rows []struct {
				VariantID      string                 `json:"variant_id"`
				SKU            string                 `json:"sku"`
				VariantName    string                 `json:"variant_name"`
				Price          map[string]interface{} `json:"price"`
				GlobalFallback map[string]interface{} `json:"global_fallback"`
				PriceScope     string                 `json:"price_scope"`
			} `json:"rows"`
			Total    int    `json:"total"`
			Currency string `json:"currency"`
			StoreID  string `json:"store_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	d := body.Data
	if d.Total != 42 || d.Currency != "PLN" || d.StoreID != "s-1" || len(d.Rows) != 3 {
		t.Fatalf("data = %+v", d)
	}
	if d.Rows[0].PriceScope != "store" || d.Rows[0].Price["amount"] != float64(1299) || d.Rows[0].VariantName != "Red" {
		t.Fatalf("store row = %+v", d.Rows[0])
	}
	if d.Rows[1].PriceScope != "unset" || d.Rows[1].Price != nil || d.Rows[1].GlobalFallback["amount"] != float64(999) {
		t.Fatalf("fallback row = %+v", d.Rows[1])
	}
	if d.Rows[2].PriceScope != "unset" || d.Rows[2].GlobalFallback != nil {
		t.Fatalf("unset row = %+v", d.Rows[2])
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != string(adminapp.AuditPriceRead) {
		t.Fatalf("audits = %+v", audits.inserted)
	}

	// Global scope: an own row is "global".
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, withAdminFullScope(httptest.NewRequest(http.MethodGet, "/api/v1/admin/prices", nil), "admin-1", "", "pl", "PLN"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"price_scope":"global"`) || grid.filter.Limit != 20 {
		t.Fatalf("global: %d %s (limit %d)", rec.Code, rec.Body.String(), grid.filter.Limit)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, withAdminFullScope(httptest.NewRequest(http.MethodGet, "/api/v1/admin/prices?limit=200", nil), "admin-1", "s-1", "pl", "PLN"))
	if rec.Code != http.StatusOK || grid.filter.Limit != 200 {
		t.Fatalf("limit 200: %d, limit %d; want 200 (PR-2152)", rec.Code, grid.filter.Limit)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, withAdminFullScope(httptest.NewRequest(http.MethodGet, "/api/v1/admin/prices?limit=201", nil), "admin-1", "s-1", "pl", "PLN"))
	if rec.Code != http.StatusOK || grid.filter.Limit != 200 {
		t.Fatalf("limit 201: %d, limit %d; want clamped to 200", rec.Code, grid.filter.Limit)
	}
	for _, q := range []string{"limit=0", "sku=" + strings.Repeat("x", 101), "product=" + strings.Repeat("x", 101)} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, withAdminFullScope(httptest.NewRequest(http.MethodGet, "/api/v1/admin/prices?"+q, nil), "admin-1", "s-1", "pl", "PLN"))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.9s: status = %d, want 422", q, rec.Code)
		}
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/prices", nil))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "currency context is required") {
		t.Fatalf("no currency: %d %s", rec.Code, rec.Body.String())
	}
}

func putBatch(t *testing.T, mux *http.ServeMux, store string, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/prices/batch", strings.NewReader(body))
	mux.ServeHTTP(rec, withAdminFullScope(req, "admin-1", store, "pl", "PLN"))
	return rec
}

func TestPriceGridAdmin_SaveBatchWritesAllAndPublishesPerRow(t *testing.T) {
	grid := &fakePriceGrid{}
	bus := event.NewBus(logger.New("error"))
	var mu sync.Mutex
	var events []pricing.PriceUpsertedData
	bus.On(pricing.EventPriceUpserted, func(_ context.Context, evt event.Event) error {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, evt.Data.(pricing.PriceUpsertedData))
		return nil
	})
	mux, audits := newPriceGridMux(grid, bus)
	rec := putBatch(t, mux, "s-1", `{"store_id":"s-1","currency":"PLN","prices":[{"variant_id":"`+gridVariantA+`","amount":1299},{"variant_id":"`+gridVariantB+`","amount":0}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if grid.store != "s-1" || len(grid.written) != 2 || grid.written[1].Amount != 0 {
		t.Fatalf("written store=%q rows=%+v", grid.store, grid.written)
	}
	if !strings.Contains(rec.Body.String(), `"saved":2`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	mu.Lock()
	if len(events) != 2 || events[0].VariantID != gridVariantA || events[0].ProductID != "prod-1" || events[0].StoreID != "s-1" || events[0].Currency != "PLN" || events[0].Amount != 1299 {
		t.Fatalf("events = %+v", events)
	}
	mu.Unlock()
	if len(audits.inserted) != 1 {
		t.Fatalf("want one audit entry, got %d", len(audits.inserted))
	}
	a := audits.inserted[0]
	if a.Action != "price.batch_update" || a.Result != "success" {
		t.Fatalf("audit = %+v", a)
	}
	if ids, _ := a.Metadata["variant_ids"].([]string); len(ids) != 2 || a.Metadata["count"] != 2 {
		t.Fatalf("audit metadata = %+v", a.Metadata)
	}
}

func TestPriceGridAdmin_SaveBatchRefusals(t *testing.T) {
	grid := &fakePriceGrid{}
	mux, audits := newPriceGridMux(grid, nil)
	row := `{"variant_id":"` + gridVariantA + `","amount":5}`
	for name, tc := range map[string]struct {
		store, body, want string
	}{
		"store changed":    {"s-2", `{"store_id":"s-1","currency":"PLN","prices":[` + row + `]}`, "the store or currency changed"},
		"currency changed": {"s-1", `{"store_id":"s-1","currency":"EUR","prices":[` + row + `]}`, "the store or currency changed"},
		"store missing":    {"", `{"currency":"PLN","prices":[` + row + `]}`, "the store or currency changed"},
		"amount missing":   {"s-1", `{"store_id":"s-1","currency":"PLN","prices":[{"variant_id":"` + gridVariantA + `"}]}`, "amount is required on every row"},
		"unknown field":    {"s-1", `{"store_id":"s-1","currency":"PLN","prices":[],"x":1}`, "invalid request body"},
		"empty":            {"s-1", `{"store_id":"s-1","currency":"PLN","prices":[]}`, "change at least one price"},
	} {
		rec := putBatch(t, mux, tc.store, tc.body)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if grid.written != nil {
		t.Fatal("nothing must be written")
	}

	grid.refuse = []pricing.PriceBatchRowError{{VariantID: gridVariantB, Message: "grouped products have no own price"}}
	audits.inserted = nil
	rec := putBatch(t, mux, "", `{"store_id":"","currency":"PLN","prices":[`+row+`,{"variant_id":"`+gridVariantB+`","amount":3}]}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
			Details struct {
				Rows []struct {
					VariantID string `json:"variant_id"`
					Message   string `json:"message"`
				} `json:"rows"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Message != "1 price could not be saved; nothing was saved" || len(body.Error.Details.Rows) != 1 ||
		body.Error.Details.Rows[0].VariantID != gridVariantB || body.Error.Details.Rows[0].Message != "grouped products have no own price" {
		t.Fatalf("error = %+v", body.Error)
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Result != "error" {
		t.Fatalf("audit = %+v", audits.inserted)
	}
}
