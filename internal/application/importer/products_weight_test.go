package importer_test

import (
	"context"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

func importWeightCSV(t *testing.T, csv string, existing *catalog.Product) (*importer.Result, *mockProductRepo, *mockVariantRepo) {
	t.Helper()
	prodRepo := &mockProductRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		if existing != nil && slug == existing.Slug {
			return existing, nil
		}
		return nil, nil
	}}
	varRepo := &mockVariantRepo{}
	result, err := importer.NewProductImporter(prodRepo, varRepo, nil).Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result, prodRepo, varRepo
}

func grams(n int64) *int64 { return &n }

func gramsEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func hasError(result *importer.Result, part string) bool {
	for _, e := range result.Errors {
		if strings.Contains(e, part) {
			return true
		}
	}
	return false
}

// PR-2130: weight columns set the product weight, the "has weight" flag and
// each variant's weight override on create; they are not attributes.
func TestImport_WeightColumnsOnCreate(t *testing.T) {
	csv := "name,slug,sku,has_weight,weight_kg,variant_weight_kg\n" +
		"Mug,mug,MUG-S,true,\"0,35\",\n" +
		"Mug,mug,MUG-L,true,0.35,0.5\n" +
		"Gift card,gift,GIFT-1,false,,\n"
	result, prodRepo, varRepo := importWeightCSV(t, csv, nil)
	if len(result.Errors) > 0 || result.Products != 2 || result.Variants != 3 {
		t.Fatalf("result = %+v", result)
	}
	bySlug := map[string]*catalog.Product{}
	for _, p := range prodRepo.products {
		bySlug[p.Slug] = p
	}
	if mug := bySlug["mug"]; !mug.HasWeight || !gramsEqual(mug.WeightGrams, grams(350)) {
		t.Fatalf("mug = has %v weight %v", mug.HasWeight, mug.WeightGrams)
	}
	if gift := bySlug["gift"]; gift.HasWeight || gift.WeightGrams != nil {
		t.Fatalf("gift = has %v weight %v", gift.HasWeight, gift.WeightGrams)
	}
	bySKU := map[string]*catalog.Variant{}
	for _, v := range varRepo.variants {
		bySKU[v.SKU] = v
		for k := range v.Attributes {
			if strings.Contains(k, "weight") {
				t.Fatalf("weight column stored as attribute %q on %s", k, v.SKU)
			}
		}
	}
	if bySKU["MUG-S"].WeightGrams != nil || !gramsEqual(bySKU["MUG-L"].WeightGrams, grams(500)) {
		t.Fatalf("variant weights = %v / %v", bySKU["MUG-S"].WeightGrams, bySKU["MUG-L"].WeightGrams)
	}
}

func TestImport_HasWeightBlankUsesTypeDefault(t *testing.T) {
	csv := "name,slug,sku,type,has_weight\n" +
		"Mug,mug,MUG-1,simple,\n" +
		"Ticket,ticket,TIX-1,virtual,\n"
	result, prodRepo, _ := importWeightCSV(t, csv, nil)
	if len(result.Errors) > 0 {
		t.Fatalf("errors = %v", result.Errors)
	}
	for _, p := range prodRepo.products {
		if want := p.Type == catalog.TypeSimple; p.HasWeight != want {
			t.Fatalf("%s: has_weight = %v, want %v", p.Slug, p.HasWeight, want)
		}
	}
}

func TestImport_WeightInvalidValues(t *testing.T) {
	for _, tc := range []struct{ csv, want string }{
		{"name,slug,sku,weight_kg\nMug,mug,M1,1.2345\n", "weight_kg"},
		{"name,slug,sku,weight_kg\nMug,mug,M1,-1\n", "weight_kg"},
		{"name,slug,sku,variant_weight_kg\nMug,mug,M1,abc\n", "variant_weight_kg"},
		{"name,slug,sku,has_weight\nMug,mug,M1,yes\n", "invalid has_weight"},
	} {
		result, prodRepo, _ := importWeightCSV(t, tc.csv, nil)
		if len(prodRepo.products) != 0 || !hasError(result, tc.want) {
			t.Fatalf("%q: errors = %v, products = %d", tc.csv, result.Errors, len(prodRepo.products))
		}
	}
}

func TestImport_WeightConflictInSlugGroup(t *testing.T) {
	csv := "name,slug,sku,weight_kg\nMug,mug,M1,0.35\nMug,mug,M2,\n"
	result, prodRepo, _ := importWeightCSV(t, csv, nil)
	if len(prodRepo.products) != 0 || !hasError(result, "conflicting weight_kg/weight_lb values") {
		t.Fatalf("errors = %v", result.Errors)
	}
}

// PR-2130: like the other product columns, weight is create-only. The same
// value adds variants; a different value skips the slug.
func TestImport_WeightOnExistingProduct(t *testing.T) {
	existing := &catalog.Product{ID: "p1", Name: "Mug", Slug: "mug", Type: catalog.TypeSimple, HasWeight: true, WeightGrams: grams(350)}

	result, _, varRepo := importWeightCSV(t, "name,slug,sku,has_weight,weight_kg,variant_weight_kg\nMug,mug,MUG-XL,true,\"0,350\",0.7\n", existing)
	if len(result.Errors) > 0 || len(varRepo.variants) != 1 || !gramsEqual(varRepo.variants[0].WeightGrams, grams(700)) {
		t.Fatalf("same weight: errors %v variants %+v", result.Errors, varRepo.variants)
	}

	result, _, varRepo = importWeightCSV(t, "name,slug,sku,weight_kg\nMug,mug,MUG-XL,0.4\n", existing)
	if len(varRepo.variants) != 0 || !hasError(result, "weight_kg/weight_lb updates via CSV are not supported") {
		t.Fatalf("other weight: errors %v", result.Errors)
	}

	result, _, varRepo = importWeightCSV(t, "name,slug,sku,has_weight\nMug,mug,MUG-XL,false\n", existing)
	if len(varRepo.variants) != 0 || !hasError(result, "has_weight updates via CSV are not supported") {
		t.Fatalf("other has_weight: errors %v", result.Errors)
	}

	result, _, varRepo = importWeightCSV(t, "name,slug,sku\nMug,mug,MUG-XL\n", existing)
	if len(result.Errors) > 0 || len(varRepo.variants) != 1 {
		t.Fatalf("no weight columns: errors %v", result.Errors)
	}
}

// PR-2215: weight_lb and variant_weight_lb take pounds; a product may use kg
// on one row and lb on another as long as the grams agree.
func TestImport_WeightLbColumns(t *testing.T) {
	csv := "name,slug,sku,weight_lb,weight_kg,variant_weight_lb\n" +
		"Mug,mug,MUG-S,\"1,5\",,\n" +
		"Mug,mug,MUG-L,,0.68,2\n"
	result, prodRepo, varRepo := importWeightCSV(t, csv, nil)
	if len(result.Errors) > 0 || result.Products != 1 || result.Variants != 2 {
		t.Fatalf("result = %+v", result)
	}
	if !gramsEqual(prodRepo.products[0].WeightGrams, grams(680)) {
		t.Fatalf("product weight = %v, want 680 g", prodRepo.products[0].WeightGrams)
	}
	for _, v := range varRepo.variants {
		want := map[string]*int64{"MUG-S": nil, "MUG-L": grams(907)}[v.SKU]
		if !gramsEqual(v.WeightGrams, want) {
			t.Fatalf("%s weight = %v, want %v", v.SKU, v.WeightGrams, want)
		}
		if _, ok := v.Attributes["weight_lb"]; ok {
			t.Fatalf("%s: weight_lb stored as an attribute", v.SKU)
		}
		if _, ok := v.Attributes["variant_weight_lb"]; ok {
			t.Fatalf("%s: variant_weight_lb stored as an attribute", v.SKU)
		}
	}
}

func TestImport_WeightKgAndLbOnOneRow(t *testing.T) {
	for _, csv := range []string{
		"name,slug,sku,weight_kg,weight_lb\nMug,mug,MUG-S,0.68,1.5\n",
		"name,slug,sku,variant_weight_kg,variant_weight_lb\nMug,mug,MUG-S,0.68,1.5\n",
	} {
		result, prodRepo, _ := importWeightCSV(t, csv, nil)
		if len(prodRepo.products) != 0 || !hasError(result, "set either") {
			t.Fatalf("csv %q: errors = %v", csv, result.Errors)
		}
	}
}

func TestImport_WeightLbInvalid(t *testing.T) {
	result, prodRepo, _ := importWeightCSV(t, "name,slug,sku,weight_lb\nMug,mug,MUG-S,1.5 lb\n", nil)
	if len(prodRepo.products) != 0 || !hasError(result, `weight_lb "1.5 lb"`) || !hasError(result, "pounds") {
		t.Fatalf("errors = %v", result.Errors)
	}
}
