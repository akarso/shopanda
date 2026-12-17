package composition_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type offerBackorders map[string]inventory.BackorderPolicy

func (b offerBackorders) BackorderPolicy(_ context.Context, id string) (inventory.BackorderPolicy, error) {
	return b[id], nil
}

func (b offerBackorders) BackorderPolicies(_ context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	out := map[string]inventory.BackorderPolicy{}
	for _, id := range ids {
		out[id] = b[id]
	}
	return out, nil
}

// PR-1982: an out-of-stock product that allows backorders is flagged.
func TestOffers_BackorderFlag(t *testing.T) {
	limit := 1
	allow := &catalog.Product{ID: "allow", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	full := &catalog.Product{ID: "full", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	refuse := &catalog.Product{ID: "refuse", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	variants := []catalog.Variant{
		{ID: "va", ProductID: "allow"},
		{ID: "vf", ProductID: "full"},
		{ID: "vr", ProductID: "refuse"},
	}
	src := offerSources(offerCatalog{
		products: []*catalog.Product{allow, full, refuse},
		variants: variants,
		stock:    map[string]int{"va": 0, "vf": -1, "vr": 0},
	})
	src.Backorders = offerBackorders{
		"allow": {Allowed: true},
		"full":  {Allowed: true, Limit: &limit},
	}

	offers, err := src.ProductOffers(context.Background(), []*catalog.Product{allow, full, refuse}, "", "EUR")
	if err != nil {
		t.Fatalf("ProductOffers: %v", err)
	}
	if !offers["allow"].Backorder || offers["allow"].InStock {
		t.Fatalf("allow = %+v, want backorder", offers["allow"])
	}
	if offers["full"].Backorder {
		t.Fatalf("full = %+v, limit reached: want no backorder", offers["full"])
	}
	if offers["refuse"].Backorder {
		t.Fatalf("refuse = %+v, want no backorder", offers["refuse"])
	}

	byVariant, err := src.VariantOffers(context.Background(), allow, variants[:1], "", "EUR")
	if err != nil {
		t.Fatalf("VariantOffers: %v", err)
	}
	if !byVariant["va"].Backorder {
		t.Fatalf("va = %+v, want backorder", byVariant["va"])
	}
}

// PR-1982b: a product whose stock is not tracked is in stock at any
// quantity and never on backorder; grouped products, dynamic-stock bundles
// and products without variants are not; an untracked leaf does not keep a
// dynamic bundle out of stock.
func TestOffers_UntrackedInStock(t *testing.T) {
	free := &catalog.Product{ID: "free", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	fixed := &catalog.Product{ID: "fixed", Type: catalog.TypeBundle, StockMode: catalog.StockModeFixed, Status: catalog.StatusActive}
	bare := &catalog.Product{ID: "bare", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	tracked := &catalog.Product{ID: "tracked", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	grouped := &catalog.Product{ID: "grouped", Type: catalog.TypeGrouped, Status: catalog.StatusActive}
	kit := &catalog.Product{ID: "kit", Type: catalog.TypeBundle, StockMode: catalog.StockModeDynamic, Status: catalog.StatusActive}
	leaf := &catalog.Product{ID: "leaf", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	variants := []catalog.Variant{
		{ID: "vfree", ProductID: "free"},
		{ID: "vfixed", ProductID: "fixed"},
		{ID: "vtracked", ProductID: "tracked"},
		{ID: "vgrouped", ProductID: "grouped"},
		{ID: "vkit", ProductID: "kit"},
		{ID: "vleaf", ProductID: "leaf"},
	}
	all := []*catalog.Product{free, fixed, bare, tracked, grouped, kit, leaf}
	src := offerSources(offerCatalog{
		products: all,
		variants: variants,
		stock:    map[string]int{"vfree": -2, "vfixed": 0, "vtracked": 0, "vleaf": 0},
		components: []catalog.BundleComponent{
			{BundleProductID: "kit", ComponentProductID: "leaf", Quantity: 1, Required: true},
		},
	})
	everyone := inventory.BackorderPolicy{Untracked: true, Allowed: true}
	src.Backorders = offerBackorders{
		"free": everyone, "fixed": everyone, "bare": everyone,
		"grouped": everyone, "kit": everyone,
		"tracked": {Allowed: true},
	}
	ctx := context.Background()

	offers, err := src.ProductOffers(ctx, all, "", "EUR")
	if err != nil {
		t.Fatalf("ProductOffers: %v", err)
	}
	for _, id := range []string{"free", "fixed"} {
		if !offers[id].InStock || offers[id].Backorder {
			t.Fatalf("%s = %+v, want in stock, no backorder", id, offers[id])
		}
	}
	for _, id := range []string{"bare", "grouped", "kit", "leaf"} {
		if offers[id].InStock {
			t.Fatalf("%s = %+v, want not in stock", id, offers[id])
		}
	}
	if !offers["tracked"].Backorder || offers["tracked"].InStock {
		t.Fatalf("tracked = %+v, want backorder", offers["tracked"])
	}

	byVariant, err := src.VariantOffers(ctx, free, variants[:1], "", "EUR")
	if err != nil || !byVariant["vfree"].InStock || byVariant["vfree"].Backorder {
		t.Fatalf("vfree = %+v, %v; want in stock, no backorder", byVariant["vfree"], err)
	}
	byVariant, err = src.VariantOffers(ctx, kit, variants[4:5], "", "EUR")
	if err != nil || byVariant["vkit"].InStock {
		t.Fatalf("vkit = %+v, %v; tracked leaf at 0: want not in stock", byVariant["vkit"], err)
	}

	src.Backorders = offerBackorders{"leaf": {Untracked: true}}
	offers, err = src.ProductOffers(ctx, []*catalog.Product{kit}, "", "EUR")
	if err != nil || !offers["kit"].InStock {
		t.Fatalf("kit = %+v, %v; untracked leaf: want in stock", offers["kit"], err)
	}
	byVariant, err = src.VariantOffers(ctx, kit, variants[4:5], "", "EUR")
	if err != nil || !byVariant["vkit"].InStock {
		t.Fatalf("vkit = %+v, %v; untracked leaf: want in stock", byVariant["vkit"], err)
	}
}
