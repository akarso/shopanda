package exporter_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// PR-1913j: tax_class carries the product tax class; empty = shop default.
func TestExport_TaxClassColumn(t *testing.T) {
	prodRepo := &mockProductRepo{products: []catalog.Product{
		{ID: "p1", Name: "Book", Slug: "book", TaxClass: "reduced"},
		{ID: "p2", Name: "Pen", Slug: "pen"},
	}}
	varRepo := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"p1": {{ID: "v1", ProductID: "p1", SKU: "BOOK-1"}},
		"p2": {{ID: "v2", ProductID: "p2", SKU: "PEN-1"}},
	}}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(prodRepo, varRepo).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	records := parseCSV(t, &buf)
	col := -1
	for i, h := range records[0] {
		if h == "tax_class" {
			col = i
		}
	}
	if col < 0 {
		t.Fatalf("no tax_class column: %v", records[0])
	}
	got := map[string]string{}
	for _, row := range records[1:] {
		got[row[1]] = row[col]
	}
	if got["book"] != "reduced" || got["pen"] != "" {
		t.Fatalf("tax_class cells = %v", got)
	}
}
