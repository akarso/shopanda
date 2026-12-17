package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

type noteStock struct{ qty int }

func (s noteStock) GetStock(_ context.Context, variantID string) (inventory.StockEntry, error) {
	return inventory.StockEntry{VariantID: variantID, Quantity: s.qty}, nil
}
func (noteStock) SetStock(context.Context, *inventory.StockEntry) error { return nil }
func (noteStock) ListStock(context.Context, int, int) ([]inventory.StockEntry, error) {
	return nil, nil
}
func (noteStock) ListInventory(context.Context, int, int, string) ([]inventory.InventoryListItem, error) {
	return nil, nil
}
func (noteStock) GetInventoryItem(context.Context, string) (inventory.InventoryListItem, error) {
	return inventory.InventoryListItem{}, nil
}

type notePolicy inventory.BackorderPolicy

func (p notePolicy) BackorderPolicy(context.Context, string) (inventory.BackorderPolicy, error) {
	return inventory.BackorderPolicy(p), nil
}
func (p notePolicy) BackorderPolicies(_ context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	out := map[string]inventory.BackorderPolicy{}
	for _, id := range ids {
		out[id] = inventory.BackorderPolicy(p)
	}
	return out, nil
}

// PR-1982: a cart line above stock on hand shows "Available on backorder";
// PR-1982b: never for a product whose stock is not tracked.
func TestCartLineOnBackorder(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		policy inventory.BackorderPolicy
		want   bool
	}{
		{"backorders", inventory.BackorderPolicy{Allowed: true}, true},
		{"refused", inventory.BackorderPolicy{}, false},
		{"untracked", inventory.BackorderPolicy{Allowed: true, Untracked: true}, false},
	}
	for _, c := range cases {
		h := (&StorefrontHandler{}).WithStockRules(noteStock{qty: 1}, notePolicy(c.policy))
		if got := h.cartLineOnBackorder(ctx, "p", "v", 2); got != c.want {
			t.Errorf("%s: note = %v, want %v", c.name, got, c.want)
		}
	}
	h := (&StorefrontHandler{}).WithStockRules(noteStock{qty: 2}, notePolicy{Allowed: true})
	if h.cartLineOnBackorder(ctx, "p", "v", 2) {
		t.Error("line within stock: want no note")
	}
}
