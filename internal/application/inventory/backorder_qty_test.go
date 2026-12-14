package inventory_test

import (
	"context"
	"strings"
	"testing"

	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type fixedBackorders map[string]inventory.BackorderPolicy

func (f fixedBackorders) BackorderPolicy(_ context.Context, productID string) (inventory.BackorderPolicy, error) {
	return f[productID], nil
}

func (f fixedBackorders) BackorderPolicies(_ context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	out := make(map[string]inventory.BackorderPolicy, len(ids))
	for _, id := range ids {
		out[id] = f[id]
	}
	return out, nil
}

// PR-1982: a product that allows backorders sells at zero, up to its limit.
func TestRejectQtyAboveAvailable_Backorders(t *testing.T) {
	limit := 3
	src := appinventory.AvailableQtySources{
		Stock: qtyStock{qty: map[string]int{"v": 0}},
		Variants: qtyVariants{variants: map[string]catalog.Variant{
			"v": {ID: "v", ProductID: "p"},
		}},
		Products: qtyProducts{products: map[string]*catalog.Product{
			"p": {ID: "p", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		}},
	}
	ctx := context.Background()

	if err := appinventory.RejectQtyAboveAvailable(ctx, src, "p", "v", 1); err == nil {
		t.Fatal("no backorder rule: want only 0 available")
	}

	src.Backorders = fixedBackorders{"p": {Allowed: true}}
	if err := appinventory.RejectQtyAboveAvailable(ctx, src, "p", "v", 50); err != nil {
		t.Fatalf("unlimited backorders: %v", err)
	}

	src.Backorders = fixedBackorders{"p": {Allowed: true, Limit: &limit}}
	if err := appinventory.RejectQtyAboveAvailable(ctx, src, "p", "v", 3); err != nil {
		t.Fatalf("within limit: %v", err)
	}
	err := appinventory.RejectQtyAboveAvailable(ctx, src, "p", "v", 4)
	if err == nil || !strings.Contains(err.Error(), "only 3 available") {
		t.Fatalf("over limit: got %v, want only 3 available", err)
	}
}
