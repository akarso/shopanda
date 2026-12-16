package catalog_test

import (
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestNormalizeProductTaxClass(t *testing.T) {
	for in, want := range map[string]string{"": "", "  ": "", "Reduced ": "reduced", "zero": "zero", "DIGITAL": "digital", "standard": "standard"} {
		got, err := catalog.NormalizeProductTaxClass(in)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"23%", "luxury", "food"} {
		if _, err := catalog.NormalizeProductTaxClass(in); !errors.Is(err, catalog.ErrInvalidProductTaxClass) {
			t.Errorf("%q: err = %v", in, err)
		}
	}
	p, err := catalog.NewProduct("p1", "Book", "book")
	if err != nil {
		t.Fatal(err)
	}
	p.TaxClass = "luxury"
	if err := p.Validate(); !errors.Is(err, catalog.ErrInvalidProductTaxClass) {
		t.Fatalf("Validate = %v", err)
	}
}
