package importer_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// PR-1913j: tax_class sets the product tax class on create; empty is the
// shop default; it is not an attribute.
func TestImport_TaxClassOnCreate(t *testing.T) {
	csv := "name,slug,sku,tax_class\n" +
		"Book,book,BOOK-1, Reduced \n" +
		"Book,book,BOOK-2,reduced\n" +
		"Pen,pen,PEN-1,\n"
	result, prodRepo, varRepo := importWeightCSV(t, csv, nil)
	if len(result.Errors) > 0 || result.Products != 2 {
		t.Fatalf("result = %+v", result)
	}
	bySlug := map[string]*catalog.Product{}
	for _, p := range prodRepo.products {
		bySlug[p.Slug] = p
	}
	if bySlug["book"].TaxClass != "reduced" || bySlug["pen"].TaxClass != "" {
		t.Fatalf("classes = book %q pen %q", bySlug["book"].TaxClass, bySlug["pen"].TaxClass)
	}
	for _, v := range varRepo.variants {
		if _, ok := v.Attributes["tax_class"]; ok {
			t.Fatalf("tax_class stored as attribute on %s", v.SKU)
		}
	}
}

func TestImport_TaxClassErrors(t *testing.T) {
	cases := []struct {
		name, csv, want string
		existing        *catalog.Product
	}{
		{"unknown", "name,slug,sku,tax_class\nBook,book,B1,23%\n", `invalid tax_class "23%": tax class must be empty (shop default) or one of standard, reduced, zero, digital`, nil},
		{"conflict", "name,slug,sku,tax_class\nBook,book,B1,reduced\nBook,book,B2,\n", `conflicting tax_class values for slug "book": (shop default), reduced`, nil},
		{"existing differs", "name,slug,sku,tax_class\nBook,book,B9,zero\n", `tax_class updates via CSV are not supported (product "book" has tax class reduced, CSV has "zero")`,
			&catalog.Product{ID: "p1", Name: "Book", Slug: "book", Type: catalog.TypeSimple, Status: catalog.StatusDraft, TaxClass: "reduced"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, prodRepo, _ := importWeightCSV(t, tc.csv, tc.existing)
			if !hasError(result, tc.want) {
				t.Fatalf("errors = %v, want %q", result.Errors, tc.want)
			}
			if len(prodRepo.products) != 0 {
				t.Fatalf("products written: %v", prodRepo.products)
			}
		})
	}
}

// An existing product with the same class, or an empty cell, is not a
// mismatch (export → import round trip).
func TestImport_TaxClassExistingSame(t *testing.T) {
	existing := &catalog.Product{ID: "p1", Name: "Book", Slug: "book", Type: catalog.TypeSimple, Status: catalog.StatusDraft, TaxClass: "reduced"}
	result, _, _ := importWeightCSV(t, "name,slug,sku,tax_class\nBook,book,B9,REDUCED\nBook,book,B10,reduced\n", existing)
	if hasError(result, "tax_class") {
		t.Fatalf("errors = %v", result.Errors)
	}
	result, _, _ = importWeightCSV(t, "name,slug,sku,tax_class\nBook,book,B11,\n", existing)
	if hasError(result, "tax_class") {
		t.Fatalf("errors = %v", result.Errors)
	}
}
