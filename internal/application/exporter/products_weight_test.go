package exporter_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

func weightGrams(n int64) *int64 { return &n }

// PR-2130: product CSV carries has_weight, weight_kg (product) and
// variant_weight_kg (override) in kg, and export → import keeps them.
func TestProductCSV_WeightRoundTrip(t *testing.T) {
	src := &mockProductRepo{products: []catalog.Product{
		{ID: "mug", Name: "Mug", Slug: "mug", Type: catalog.TypeSimple, Status: catalog.StatusDraft,
			HasWeight: true, WeightGrams: weightGrams(1250), VisibilityModes: catalog.DefaultVisibilityAxes()},
		{ID: "tbd", Name: "Box", Slug: "box", Type: catalog.TypeSimple, Status: catalog.StatusDraft,
			HasWeight: true, VisibilityModes: catalog.DefaultVisibilityAxes()},
		{ID: "gift", Name: "Gift card", Slug: "gift", Type: catalog.TypeVirtual, Status: catalog.StatusDraft,
			HasWeight: false, VisibilityModes: catalog.DefaultVisibilityAxes()},
	}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"mug":  {{ID: "v1", ProductID: "mug", SKU: "MUG-S"}, {ID: "v2", ProductID: "mug", SKU: "MUG-L", WeightGrams: weightGrams(1500)}},
		"tbd":  {{ID: "v3", ProductID: "tbd", SKU: "BOX-1"}},
		"gift": {{ID: "v4", ProductID: "gift", SKU: "GIFT-1"}},
	}}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	records := parseCSV(t, bytes.NewBuffer(buf.Bytes()))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	cells := map[string][3]string{}
	for _, r := range records[1:] {
		cells[r[col["sku"]]] = [3]string{r[col["has_weight"]], r[col["weight_kg"]], r[col["variant_weight_kg"]]}
	}
	for sku, want := range map[string][3]string{
		"MUG-S": {"true", "1.25", ""}, "MUG-L": {"true", "1.25", "1.5"},
		"BOX-1": {"true", "", ""}, "GIFT-1": {"false", "", ""},
	} {
		if cells[sku] != want {
			t.Fatalf("%s cells = %v, want %v", sku, cells[sku], want)
		}
	}

	dst := &roundTripProductRepo{}
	dstVars := &recordingVariantRepo{}
	res, err := importer.NewProductImporter(dst, dstVars, nil).Import(context.Background(), bytes.NewReader(buf.Bytes()))
	if err != nil || len(res.Errors) != 0 || res.Products != 3 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	for _, p := range dst.products {
		want := src.products[map[string]int{"mug": 0, "box": 1, "gift": 2}[p.Slug]]
		if p.HasWeight != want.HasWeight || !sameGrams(p.WeightGrams, want.WeightGrams) {
			t.Fatalf("%s: has %v weight %v, want %v %v", p.Slug, p.HasWeight, p.WeightGrams, want.HasWeight, want.WeightGrams)
		}
	}
	for _, v := range dstVars.variants {
		if v.SKU == "MUG-L" && !sameGrams(v.WeightGrams, weightGrams(1500)) || v.SKU != "MUG-L" && v.WeightGrams != nil {
			t.Fatalf("%s weight = %v", v.SKU, v.WeightGrams)
		}
	}
}

func sameGrams(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// PR-2215: a shop in lb exports weight_lb and variant_weight_lb, and the file
// imports back to the same grams.
func TestProductCSV_WeightLbRoundTrip(t *testing.T) {
	src := &mockProductRepo{products: []catalog.Product{
		{ID: "mug", Name: "Mug", Slug: "mug", Type: catalog.TypeSimple, Status: catalog.StatusDraft,
			HasWeight: true, WeightGrams: weightGrams(1250), VisibilityModes: catalog.DefaultVisibilityAxes()},
	}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"mug": {{ID: "v1", ProductID: "mug", SKU: "MUG-S"}, {ID: "v2", ProductID: "mug", SKU: "MUG-L", WeightGrams: weightGrams(1500),
			Attributes: map[string]interface{}{"weight_lb": "attr"}}},
	}}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).WithWeightUnit("lb").Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	records := parseCSV(t, bytes.NewBuffer(buf.Bytes()))
	col := map[string]int{}
	for i, h := range records[0] {
		if _, dup := col[h]; dup {
			t.Fatalf("header %q twice: %v", h, records[0])
		}
		col[h] = i
	}
	for _, kg := range []string{"weight_kg", "variant_weight_kg"} {
		if _, ok := col[kg]; ok {
			t.Fatalf("lb export has %s: %v", kg, records[0])
		}
	}
	cells := map[string][2]string{}
	for _, r := range records[1:] {
		cells[r[col["sku"]]] = [2]string{r[col["weight_lb"]], r[col["variant_weight_lb"]]}
	}
	if cells["MUG-S"] != [2]string{"2.756", ""} || cells["MUG-L"] != [2]string{"2.756", "3.307"} {
		t.Fatalf("cells = %v", cells)
	}

	dst := &roundTripProductRepo{}
	dstVars := &recordingVariantRepo{}
	res, err := importer.NewProductImporter(dst, dstVars, nil).Import(context.Background(), bytes.NewReader(buf.Bytes()))
	if err != nil || len(res.Errors) != 0 || res.Products != 1 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	if !sameGrams(dst.products[0].WeightGrams, weightGrams(1250)) {
		t.Fatalf("product weight = %v", dst.products[0].WeightGrams)
	}
	for _, v := range dstVars.variants {
		if v.SKU == "MUG-L" && !sameGrams(v.WeightGrams, weightGrams(1500)) {
			t.Fatalf("%s weight = %v", v.SKU, v.WeightGrams)
		}
	}
}
