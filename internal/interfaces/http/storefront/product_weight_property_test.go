package storefront

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
)

// PR-1992: the PDP specifications show the weight when it is entered.
func TestStorefrontProductWeightProperty(t *testing.T) {
	g := int64(1250)
	props := []StorefrontProductProperty{{Label: "Brand", Value: "Northline"}}
	got := withStorefrontProductWeight(storefrontText{}, locale.New("en-US"), props, &catalog.Product{Type: catalog.TypeSimple, HasWeight: true, WeightGrams: &g})
	if len(got) != 2 || got[1] != (StorefrontProductProperty{Label: "Weight", Value: "1.25\u00a0kg"}) {
		t.Fatalf("properties = %+v", got)
	}
	for _, p := range []*catalog.Product{
		{Type: catalog.TypeSimple, HasWeight: true},
		{Type: catalog.TypeSimple, HasWeight: false, WeightGrams: &g},
		{Type: catalog.TypeVirtual, HasWeight: true, WeightGrams: &g},
		nil,
	} {
		if got := withStorefrontProductWeight(storefrontText{}, locale.New(""), nil, p); len(got) != 0 {
			t.Fatalf("no weight line expected for %+v, got %+v", p, got)
		}
	}
}

// PR-2213: the weight follows the store's unit and format locale.
func TestStorefrontProductWeightProperty_UnitAndLocale(t *testing.T) {
	g := int64(680)
	p := &catalog.Product{Type: catalog.TypeSimple, HasWeight: true, WeightGrams: &g}
	for _, c := range []struct {
		s    locale.Settings
		want string
	}{
		{locale.Settings{Format: "pl-PL", WeightUnit: locale.WeightKg}, "0,68\u00a0kg"},
		{locale.Settings{Format: "en-US", WeightUnit: locale.WeightLb}, "1.5\u00a0lb"},
	} {
		got := withStorefrontProductWeight(storefrontText{}, locale.ForSettings(c.s), nil, p)
		if len(got) != 1 || got[0].Value != c.want {
			t.Errorf("%+v: properties = %+v, want %q", c.s, got, c.want)
		}
	}
}
