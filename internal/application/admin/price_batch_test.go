package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakePriceBatchWriter struct {
	calls   int
	store   string
	cur     string
	rows    []pricing.PriceBatchRow
	refused []pricing.PriceBatchRowError
}

func (f *fakePriceBatchWriter) WritePriceBatch(_ context.Context, storeID, currency string, rows []pricing.PriceBatchRow) ([]pricing.WrittenPrice, error) {
	f.calls++
	f.store, f.cur, f.rows = storeID, currency, rows
	if len(f.refused) > 0 {
		return nil, &pricing.PriceBatchRefusedError{Rows: f.refused}
	}
	out := make([]pricing.WrittenPrice, 0, len(rows))
	for _, r := range rows {
		out = append(out, pricing.WrittenPrice{VariantID: r.VariantID, Amount: r.Amount})
	}
	return out, nil
}

const (
	pbVariantA = "6f1c2d3e-4b5a-4c6d-8e7f-0a1b2c3d4e5f"
	pbVariantB = "7a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
)

// PR-1972b: the batch is checked as a whole; a bad row refuses everything
// and every bad row is named.
func TestPriceBatch_ApplyRefusesTheWholeBatch(t *testing.T) {
	w := &fakePriceBatchWriter{}
	b := admin.NewPriceBatch(w)
	_, err := b.Apply(context.Background(), "s-1", "PLN", []pricing.PriceBatchRow{
		{VariantID: pbVariantA, Amount: 100},
		{VariantID: "nope", Amount: 5},
		{VariantID: strings.ToUpper(pbVariantA), Amount: 7},
		{VariantID: pbVariantB, Amount: -1},
	})
	var refused *pricing.PriceBatchRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want PriceBatchRefusedError", err)
	}
	want := []pricing.PriceBatchRowError{
		{VariantID: "nope", Message: "invalid variant id"},
		{VariantID: pbVariantA, Message: "variant listed twice"},
		{VariantID: pbVariantB, Message: "price must be 0 or more"},
	}
	if len(refused.Rows) != len(want) {
		t.Fatalf("refused = %+v, want %+v", refused.Rows, want)
	}
	for i := range want {
		if refused.Rows[i] != want[i] {
			t.Fatalf("refused[%d] = %+v, want %+v", i, refused.Rows[i], want[i])
		}
	}
	if w.calls != 0 {
		t.Fatal("writer must not be called when a row is refused")
	}
	if !strings.Contains(err.Error(), "3 prices could not be saved; nothing was saved") {
		t.Fatalf("message = %q", err.Error())
	}
}

func TestPriceBatch_ApplyLimitsAndPassThrough(t *testing.T) {
	w := &fakePriceBatchWriter{}
	b := admin.NewPriceBatch(w)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		currency string
		rows     int
	}{
		"empty":        {"PLN", 0},
		"over the cap": {"PLN", pricing.MaxPriceBatchRows + 1},
		"bad currency": {"pln", 1},
	} {
		rows := make([]pricing.PriceBatchRow, tc.rows)
		for i := range rows {
			rows[i] = pricing.PriceBatchRow{VariantID: pbVariantA, Amount: 1}
		}
		if _, err := b.Apply(ctx, "", tc.currency, rows); !apperror.Is(err, apperror.CodeValidation) {
			t.Fatalf("%s: err = %v, want validation", name, err)
		}
	}
	if w.calls != 0 {
		t.Fatal("writer called for a refused batch")
	}

	written, err := b.Apply(ctx, "", "PLN", []pricing.PriceBatchRow{{VariantID: " " + strings.ToUpper(pbVariantB) + " ", Amount: 0}})
	if err != nil {
		t.Fatal(err)
	}
	if w.calls != 1 || w.store != "" || w.cur != "PLN" || len(w.rows) != 1 || w.rows[0] != (pricing.PriceBatchRow{VariantID: pbVariantB, Amount: 0}) {
		t.Fatalf("writer got store=%q cur=%q rows=%+v", w.store, w.cur, w.rows)
	}
	if len(written) != 1 {
		t.Fatalf("written = %+v", written)
	}

	w.refused = []pricing.PriceBatchRowError{{VariantID: pbVariantB, Message: "variant not found"}}
	var refused *pricing.PriceBatchRefusedError
	if _, err := b.Apply(ctx, "s-1", "PLN", []pricing.PriceBatchRow{{VariantID: pbVariantB, Amount: 1}}); !errors.As(err, &refused) || refused.Rows[0].Message != "variant not found" {
		t.Fatalf("writer refusal not returned: %v", err)
	}
}
