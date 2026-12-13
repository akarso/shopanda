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
