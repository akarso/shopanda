package pricing_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func taxedItem(t *testing.T, variantID string, net int64, bps int, withMeta bool) pricing.PricingItem {
	t.Helper()
	item, err := pricing.NewPricingItem(variantID, 1, shared.MustNewMoney(net, "EUR"))
	if err != nil {
		t.Fatalf("NewPricingItem: %v", err)
	}
	if bps == 0 {
		return item
	}
	adj, err := pricing.NewAdjustment(pricing.AdjustmentTax, "tax.DE.x", shared.MustNewMoney(net*int64(bps)/10000, "EUR"))
	if err != nil {
		t.Fatalf("NewAdjustment: %v", err)
	}
	if withMeta {
		adj.Meta[pricing.AdjustmentMetaRateBps] = bps
	}
	item.Adjustments = append(item.Adjustments, adj)
	return item
}

func TestMainTaxRateBps(t *testing.T) {
	cases := []struct {
		name  string
		items func(t *testing.T) []pricing.PricingItem
		want  int
	}{
		{"no lines", func(*testing.T) []pricing.PricingItem { return nil }, 0},
		{"single rate", func(t *testing.T) []pricing.PricingItem {
			return []pricing.PricingItem{taxedItem(t, "a", 1000, 2300, true)}
		}, 2300},
		{"highest net wins, summed per rate", func(t *testing.T) []pricing.PricingItem {
			return []pricing.PricingItem{
				taxedItem(t, "a", 3000, 2300, true),
				taxedItem(t, "b", 2000, 800, true),
				taxedItem(t, "c", 2000, 800, true),
			}
		}, 800},
		{"tie goes to higher rate", func(t *testing.T) []pricing.PricingItem {
			return []pricing.PricingItem{
				taxedItem(t, "a", 2000, 800, true),
				taxedItem(t, "b", 2000, 2300, true),
			}
		}, 2300},
		{"untaxed lines count as 0%", func(t *testing.T) []pricing.PricingItem {
			return []pricing.PricingItem{
				taxedItem(t, "a", 5000, 0, true),
				taxedItem(t, "b", 1000, 2300, true),
			}
		}, 0},
		{"rate derived without meta", func(t *testing.T) []pricing.PricingItem {
			return []pricing.PricingItem{taxedItem(t, "a", 10000, 2100, false)}
		}, 2100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pricing.MainTaxRateBps(tc.items(t))
			if err != nil {
				t.Fatalf("MainTaxRateBps: %v", err)
			}
			if got != tc.want {
				t.Fatalf("MainTaxRateBps = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestMainTaxRateBps_RejectsBadMeta(t *testing.T) {
	item := taxedItem(t, "a", 1000, 2300, true)
	item.Adjustments[0].Meta[pricing.AdjustmentMetaRateBps] = "23%"
	if _, err := pricing.MainTaxRateBps([]pricing.PricingItem{item}); err == nil {
		t.Fatal("want error for non-numeric rate meta")
	}
}

// A line's discount lowers its weight: 3000 at 23% with 2000 off (net 1000)
// loses to 2000 at 8%, and a cart-discount share counts the same way.
func TestMainTaxRateBps_UsesNetAfterDiscounts(t *testing.T) {
	a := taxedItem(t, "a", 3000, 2300, true)
	disc, err := pricing.NewAdjustment(pricing.AdjustmentDiscount, "promo.a", shared.MustNewMoney(2000, "EUR"))
	if err != nil {
		t.Fatalf("NewAdjustment: %v", err)
	}
	a.Adjustments = append(a.Adjustments, disc)
	b := taxedItem(t, "b", 2000, 800, true)
	got, err := pricing.MainTaxRateBps([]pricing.PricingItem{a, b})
	if err != nil {
		t.Fatalf("MainTaxRateBps: %v", err)
	}
	if got != 800 {
		t.Fatalf("line discount: main rate = %d, want 800", got)
	}

	c := taxedItem(t, "c", 3000, 2300, true)
	c.CartDiscount = shared.MustNewMoney(2000, "EUR")
	got, err = pricing.MainTaxRateBps([]pricing.PricingItem{c, taxedItem(t, "d", 2000, 800, true)})
	if err != nil {
		t.Fatalf("MainTaxRateBps: %v", err)
	}
	if got != 800 {
		t.Fatalf("cart discount share: main rate = %d, want 800", got)
	}
}
