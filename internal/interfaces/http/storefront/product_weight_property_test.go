package storefront

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// PR-1992: the PDP specifications show the weight when it is entered.
func TestStorefrontProductWeightProperty(t *testing.T) {
	g := int64(1250)
	props := []StorefrontProductProperty{{Label: "Brand", Value: "Northline"}}
	got := withStorefrontProductWeight(props, &catalog.Product{Type: catalog.TypeSimple, HasWeight: true, WeightGrams: &g})
	if len(got) != 2 || got[1] != (StorefrontProductProperty{Label: "Weight", Value: "1.25 kg"}) {
		t.Fatalf("properties = %+v", got)
	}
	for _, p := range []*catalog.Product{
		{Type: catalog.TypeSimple, HasWeight: true},
		{Type: catalog.TypeSimple, HasWeight: false, WeightGrams: &g},
		{Type: catalog.TypeVirtual, HasWeight: true, WeightGrams: &g},
		nil,
	} {
		if got := withStorefrontProductWeight(nil, p); len(got) != 0 {
			t.Fatalf("no weight line expected for %+v, got %+v", p, got)
		}
	}
}
