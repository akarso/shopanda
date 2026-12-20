package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeStockBatchWriter struct {
	calls int
	rows  []inventory.StockBatchRow
}

func (f *fakeStockBatchWriter) WriteStockBatch(_ context.Context, rows []inventory.StockBatchRow) ([]inventory.StockBatchWritten, error) {
	f.calls++
	f.rows = rows
	return nil, nil
}

// PR-1972c: a bad row refuses the whole batch and every bad row is named.
func TestStockBatch_Apply(t *testing.T) {
	w := &fakeStockBatchWriter{}
	b := admin.NewStockBatch(w)
	ctx := context.Background()
	_, err := b.Apply(ctx, []inventory.StockBatchRow{
		{VariantID: pbVariantA, OnHand: 5, ExpectedOnHand: 3},
		{VariantID: "x", OnHand: 1},
		{VariantID: strings.ToUpper(pbVariantA), OnHand: 2},
		{VariantID: pbVariantB, OnHand: -1},
	})
	var refused *inventory.StockBatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 3 || refused.Conflict() {
		t.Fatalf("err = %v", err)
	}
	for i, msg := range []string{"invalid variant id", "variant listed twice", "on hand must be 0 or more"} {
		if refused.Rows[i].Message != msg {
			t.Fatalf("row %d = %+v, want %q", i, refused.Rows[i], msg)
		}
	}
	if w.calls != 0 {
		t.Fatal("writer called for a refused batch")
	}
	for _, n := range []int{0, inventory.MaxStockBatchRows + 1} {
		rows := make([]inventory.StockBatchRow, n)
		for i := range rows {
			rows[i] = inventory.StockBatchRow{VariantID: pbVariantA}
		}
		if _, err := b.Apply(ctx, rows); !apperror.Is(err, apperror.CodeValidation) {
			t.Fatalf("%d rows: err = %v, want validation", n, err)
		}
	}
	if _, err := b.Apply(ctx, []inventory.StockBatchRow{{VariantID: " " + strings.ToUpper(pbVariantB), OnHand: 0, ExpectedOnHand: -2}}); err != nil {
		t.Fatal(err)
	}
	if w.calls != 1 || w.rows[0] != (inventory.StockBatchRow{VariantID: pbVariantB, OnHand: 0, ExpectedOnHand: -2}) {
		t.Fatalf("writer rows = %+v", w.rows)
	}
}
