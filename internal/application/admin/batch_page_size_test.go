package admin_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/platform/httpx"
)

// PR-2152: Bulk prices and Inventory save a whole page at once, so a batch
// holds as many rows as the largest admin page (200).
func TestBatches_HoldAFullAdminPage(t *testing.T) {
	if pricing.MaxPriceBatchRows != httpx.MaxAdminPaginationLimit || inventory.MaxStockBatchRows != httpx.MaxAdminPaginationLimit {
		t.Fatalf("batch caps %d / %d, admin page %d", pricing.MaxPriceBatchRows, inventory.MaxStockBatchRows, httpx.MaxAdminPaginationLimit)
	}
	ctx := context.Background()
	n := httpx.MaxAdminPaginationLimit
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
	}

	pw := &fakePriceBatchWriter{}
	prices := make([]pricing.PriceBatchRow, n)
	for i := range prices {
		prices[i] = pricing.PriceBatchRow{VariantID: ids[i], Amount: int64(i)}
	}
	if _, err := admin.NewPriceBatch(pw).Apply(ctx, "", "PLN", prices); err != nil || pw.calls != 1 {
		t.Fatalf("%d prices: err %v, calls %d", n, err, pw.calls)
	}

	sw := &fakeStockBatchWriter{}
	stock := make([]inventory.StockBatchRow, n)
	for i := range stock {
		stock[i] = inventory.StockBatchRow{VariantID: ids[i], OnHand: 1}
	}
	if _, err := admin.NewStockBatch(sw).Apply(ctx, stock); err != nil || sw.calls != 1 {
		t.Fatalf("%d stock rows: err %v, calls %d", n, err, sw.calls)
	}
}
