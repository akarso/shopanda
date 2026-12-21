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
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type fakeInventoryGrid struct {
	items   []inventory.InventoryListItem
	total   int
	filter  *inventory.InventoryGridFilter
	rows    []inventory.StockBatchRow
	refuse  []inventory.StockBatchRowError
	written []inventory.StockBatchWritten
}

func (f *fakeInventoryGrid) ListInventoryGrid(_ context.Context, filter inventory.InventoryGridFilter) ([]inventory.InventoryListItem, error) {
	f.filter = &filter
	return f.items, nil
}

func (f *fakeInventoryGrid) CountInventoryGrid(_ context.Context, _ inventory.InventoryGridFilter) (int, error) {
	return f.total, nil
}

func (f *fakeInventoryGrid) WriteStockBatch(_ context.Context, rows []inventory.StockBatchRow) ([]inventory.StockBatchWritten, error) {
	if len(f.refuse) > 0 {
		return nil, &inventory.StockBatchRefusedError{Rows: f.refuse}
	}
	f.rows = rows
	return f.written, nil
}

func newInventoryGridMux(t *testing.T, grid *fakeInventoryGrid, bus *event.Bus) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	auditor, audits := newRecordingAuditor()
	h := admin.NewInventoryAdminHandlerWithAuditor(&mockStockRepo{}, &mockVariantRepoForInventory{}, auditor).
		WithGrid(grid, adminapp.NewStockBatch(grid)).
		WithLogger(logger.New("error"))
	if bus != nil {
		h.SetBus(bus)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/inventory", h.List())
	mux.HandleFunc("PUT /api/v1/admin/inventory/batch", h.SaveBatch())
	mux.HandleFunc("PUT /api/v1/admin/inventory/{variantId}", h.Adjust())
	return mux, audits
}

// PR-1972c: the grid list takes filters, status and sort, and carries
// each row's status and the total.
func TestInventoryAdminHandler_GridList(t *testing.T) {
	grid := &fakeInventoryGrid{total: 57, items: []inventory.InventoryListItem{
		{VariantID: "v1", SKU: "A", Quantity: 25, Reserved: 5},
		{VariantID: "v2", SKU: "B", Quantity: 3},
		{VariantID: "v3", SKU: "C"},
		{VariantID: "v4", SKU: "D", Quantity: -2},
		{VariantID: "v5", SKU: "E", Quantity: 3, Untracked: true},
	}}
	mux, audits := newInventoryGridMux(t, grid, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/inventory?offset=20&limit=50&sku=%20a%20&product=mug&status=low&sort=-available", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := inventory.InventoryGridFilter{SKU: "a", Product: "mug", Status: inventory.StockStatusLow, LowThreshold: adminapp.LowStockThreshold,
		Sort: inventory.SortAvailable, Desc: true, Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Items []struct {
				Status    string `json:"status"`
				Available int    `json:"available"`
				LowStock  bool   `json:"low_stock"`
			} `json:"items"`
			Total int `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var statuses []string
	for _, it := range body.Data.Items {
		statuses = append(statuses, it.Status)
	}
	if body.Data.Total != 57 || strings.Join(statuses, ",") != "in_stock,low,out,backorder,untracked" {
		t.Fatalf("total %d statuses %v", body.Data.Total, statuses)
	}
	if !body.Data.Items[1].LowStock || body.Data.Items[4].LowStock || body.Data.Items[4].Available != 3 {
		t.Fatalf("low_stock: %+v", body.Data.Items)
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != string(adminapp.AuditStockRead) {
		t.Fatalf("audit = %+v", audits.inserted)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/inventory", nil))
	if rec.Code != http.StatusOK || grid.filter.Sort != inventory.SortSKU || grid.filter.Desc || grid.filter.Limit != 20 {
		t.Fatalf("defaults: %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"status=soon", "sort=price", "sort=-", "sku=" + strings.Repeat("x", 101), "search=" + strings.Repeat("x", 101)} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/inventory?"+q, nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.12s: status = %d, want 422", q, rec.Code)
		}
	}
}

func TestInventoryAdminHandler_SaveBatch(t *testing.T) {
	grid := &fakeInventoryGrid{written: []inventory.StockBatchWritten{
		{ProductID: "p1", SKU: "A", Set: inventory.HeldStockSet{VariantID: gridVariantA, Entered: 30, Held: 4, Before: 10, Quantity: 26}},
		{ProductID: "p2", SKU: "B", Set: inventory.HeldStockSet{VariantID: gridVariantB, Entered: 1, Held: 3, Before: 7, Quantity: 0}},
	}}
	bus := event.NewBus(logger.New("error"))
	var mu sync.Mutex
	var events []inventory.StockUpdatedData
	bus.On(inventory.EventStockUpdated, func(_ context.Context, evt event.Event) error {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, evt.Data.(inventory.StockUpdatedData))
		return nil
	})
	mux, audits := newInventoryGridMux(t, grid, bus)
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/inventory/batch", strings.NewReader(body)))
		return rec
	}
	rec := put(`{"items":[{"variant_id":"` + gridVariantA + `","on_hand":30,"expected_on_hand":14},{"variant_id":"` + gridVariantB + `","on_hand":1,"expected_on_hand":7}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":2`) {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(grid.rows) != 2 || grid.rows[0] != (inventory.StockBatchRow{VariantID: gridVariantA, OnHand: 30, ExpectedOnHand: 14}) {
		t.Fatalf("rows = %+v", grid.rows)
	}
	mu.Lock()
	if len(events) != 2 || events[0].ProductID != "p1" || events[0].VariantID != gridVariantA || events[0].SKU != "A" ||
		events[0].OnHand == nil || *events[0].OnHand != 26 || events[1].OnHand == nil || *events[1].OnHand != 0 {
		t.Fatalf("events = %+v", events)
	}
	mu.Unlock()
	if len(audits.inserted) != 1 || audits.inserted[0].Action != "stock.batch_update" || audits.inserted[0].Result != "success" {
		t.Fatalf("audit = %+v", audits.inserted)
	}
	changes, _ := audits.inserted[0].Metadata["changes"].([]interface{})
	if len(changes) != 2 {
		t.Fatalf("audit changes = %+v", audits.inserted[0].Metadata)
	}
	first := changes[0].(map[string]interface{})
	second := changes[1].(map[string]interface{})
	if first["quantity_before"] != 14 || first["quantity_after"] != 30 || first["held"] != 4 || first["quantity_entered"] != nil {
		t.Fatalf("audit change = %+v", first)
	}
	if second["quantity_entered"] != 1 || second["quantity_after"] != 3 {
		t.Fatalf("below-held change = %+v", second)
	}

	for name, body := range map[string]string{
		"missing expected": `{"items":[{"variant_id":"` + gridVariantA + `","on_hand":3}]}`,
		"unknown field":    `{"items":[],"x":1}`,
		"empty":            `{"items":[]}`,
	} {
		if rec := put(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	cur := 7
	grid.refuse = []inventory.StockBatchRowError{{VariantID: gridVariantB, Message: "on hand changed to 7 since the page was loaded", CurrentOnHand: &cur}}
	rec = put(`{"items":[{"variant_id":"` + gridVariantB + `","on_hand":1,"expected_on_hand":9}]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"current_on_hand":7`) || !strings.Contains(rec.Body.String(), "nothing was saved") {
		t.Fatalf("conflict: %d %s", rec.Code, rec.Body.String())
	}
	grid.refuse = []inventory.StockBatchRowError{{VariantID: gridVariantB, Message: "dynamic bundle products cannot have their own stock"}}
	rec = put(`{"items":[{"variant_id":"` + gridVariantB + `","on_hand":1,"expected_on_hand":9}]}`)
	if rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), "current_on_hand") || !strings.Contains(rec.Body.String(), `"rows":[{`) {
		t.Fatalf("refusal: %d %s", rec.Code, rec.Body.String())
	}
}
