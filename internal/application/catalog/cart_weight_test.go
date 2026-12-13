package catalog

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestCartWeight_UsesLookups(t *testing.T) {
	kg := int64(1000)
	products := map[string]*catalog.Product{
		"p1": {ID: "p1", Type: catalog.TypeSimple, HasWeight: true, WeightGrams: &kg},
		"p2": {ID: "p2", Type: catalog.TypeDownloadable, HasWeight: true},
	}
	variants := map[string]*catalog.Variant{
		"v1": {ID: "v1", ProductID: "p1"},
		"v2": {ID: "v2", ProductID: "p2"},
	}
	c := &cart.Cart{Items: []cart.Item{{VariantID: "v1", Quantity: 3}, {VariantID: "v2", Quantity: 1}}}
	w := CartWeight(context.Background(), c, nil, nil,
		func(id string) *catalog.Variant { return variants[id] },
		func(id string) *catalog.Product { return products[id] })
	if w.Grams != 3000 || w.Unknown {
		t.Fatalf("weight = %+v, want 3000 g known", w)
	}
	c.Items = append(c.Items, cart.Item{VariantID: "gone", Quantity: 1})
	w = CartWeight(context.Background(), c, nil, nil,
		func(id string) *catalog.Variant { return variants[id] },
		func(id string) *catalog.Product { return products[id] })
	if !w.Unknown {
		t.Fatal("a line that cannot be loaded must make the weight unknown")
	}
}
