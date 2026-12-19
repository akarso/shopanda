package importer_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type importGroups struct {
	err   error
	calls int
}

func (g *importGroups) ListGroups(context.Context) ([]catalog.AttributeGroup, error) {
	g.calls++
	return []catalog.AttributeGroup{
		{Code: "apparel", Label: "Apparel", PerProduct: true},
		{Code: "basic", Label: "Basic"},
	}, g.err
}

func importGroupCSV(t *testing.T, csv string, existing *catalog.Product, groups importer.AttributeGroupLister) (*importer.Result, *mockProductRepo, *mockVariantRepo) {
	t.Helper()
	prodRepo := &mockProductRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		if existing != nil && slug == existing.Slug {
			return existing, nil
		}
		return nil, nil
	}}
	varRepo := &mockVariantRepo{}
	imp := importer.NewProductImporter(prodRepo, varRepo, nil)
	if groups != nil {
		imp = imp.WithAttributeGroups(groups)
	}
	result, err := imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result, prodRepo, varRepo
}

// PR-2157b: attribute_group sets the product's group on create; empty is
// none; it is not an attribute; the groups are read once.
func TestImport_AttributeGroupOnCreate(t *testing.T) {
	csv := "name,slug,sku,attribute_group\n" +
		"Shirt,shirt,SHIRT-1, apparel \n" +
		"Shirt,shirt,SHIRT-2,apparel\n" +
		"Tee,tee,TEE-1,apparel\n" +
		"Pen,pen,PEN-1,\n"
	groups := &importGroups{}
	result, prodRepo, varRepo := importGroupCSV(t, csv, nil, groups)
	if len(result.Errors) > 0 || result.Products != 3 {
		t.Fatalf("result = %+v", result)
	}
	bySlug := map[string]*catalog.Product{}
	for _, p := range prodRepo.products {
		bySlug[p.Slug] = p
	}
	if bySlug["shirt"].AttributeGroup != "apparel" || bySlug["tee"].AttributeGroup != "apparel" || bySlug["pen"].AttributeGroup != "" {
		t.Fatalf("groups = shirt %q tee %q pen %q", bySlug["shirt"].AttributeGroup, bySlug["tee"].AttributeGroup, bySlug["pen"].AttributeGroup)
	}
	if groups.calls != 1 {
		t.Fatalf("groups read %d times, want once", groups.calls)
	}
	for _, v := range varRepo.variants {
		if _, ok := v.Attributes["attribute_group"]; ok {
			t.Fatalf("attribute_group stored as attribute on %s", v.SKU)
		}
	}
	// No group set: the groups are not needed.
	result, _, _ = importGroupCSV(t, "name,slug,sku,attribute_group\nPen,pen,PEN-1,\n", nil, nil)
	if len(result.Errors) > 0 || result.Products != 1 {
		t.Fatalf("empty column without groups: %+v", result)
	}
}

func TestImport_AttributeGroupErrors(t *testing.T) {
	cases := []struct {
		name, csv, want string
		existing        *catalog.Product
		groups          importer.AttributeGroupLister
	}{
		{"on every product", "name,slug,sku,attribute_group\nShirt,shirt,S1,basic\n", `invalid attribute_group: attribute group "basic" is on every product`, nil, &importGroups{}},
		{"unknown", "name,slug,sku,attribute_group\nShirt,shirt,S1,nope\n", `invalid attribute_group: attribute group "nope" does not exist`, nil, &importGroups{}},
		{"conflict", "name,slug,sku,attribute_group\nShirt,shirt,S1,apparel\nShirt,shirt,S2,\n", `conflicting attribute_group values for slug "shirt": (none), apparel`, nil, &importGroups{}},
		{"no groups", "name,slug,sku,attribute_group\nShirt,shirt,S1,apparel\n", "attribute_group needs the attribute groups", nil, nil},
		{"read failure", "name,slug,sku,attribute_group\nShirt,shirt,S1,apparel\n", "attribute_group: could not read the attribute groups: config down", nil, &importGroups{err: errors.New("config down")}},
		{"existing differs", "name,slug,sku,attribute_group\nShirt,shirt,S9,apparel\n", `attribute_group updates via CSV are not supported (product "shirt" has group none, CSV has "apparel")`,
			&catalog.Product{ID: "p1", Name: "Shirt", Slug: "shirt", Type: catalog.TypeSimple, Status: catalog.StatusDraft}, &importGroups{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, prodRepo, _ := importGroupCSV(t, tc.csv, tc.existing, tc.groups)
			if !hasError(result, tc.want) {
				t.Fatalf("errors = %v, want %q", result.Errors, tc.want)
			}
			if len(prodRepo.products) != 0 {
				t.Fatalf("products written: %v", prodRepo.products)
			}
		})
	}
}

// An existing product with the same group, or an empty cell, is not a
// mismatch (export → import round trip); its stored group is named.
func TestImport_AttributeGroupExistingSame(t *testing.T) {
	existing := &catalog.Product{ID: "p1", Name: "Shirt", Slug: "shirt", Type: catalog.TypeSimple, Status: catalog.StatusDraft, AttributeGroup: "apparel"}
	for _, csv := range []string{
		"name,slug,sku,attribute_group\nShirt,shirt,S9,apparel\n",
		"name,slug,sku,attribute_group\nShirt,shirt,S10,\n",
	} {
		if result, _, _ := importGroupCSV(t, csv, existing, &importGroups{}); hasError(result, "attribute_group") {
			t.Fatalf("errors = %v", result.Errors)
		}
	}
	// A stale group (deleted, or put on every product) still matches, and
	// the groups are not read: a re-import of an export is not refused.
	for _, code := range []string{"retired", "basic"} {
		stale := *existing
		stale.AttributeGroup = code
		groups := &importGroups{}
		result, _, _ := importGroupCSV(t, "name,slug,sku,attribute_group\nShirt,shirt,S12,"+code+"\n", &stale, groups)
		if hasError(result, "attribute_group") || groups.calls != 0 {
			t.Fatalf("stale %s: errors = %v, group reads %d", code, result.Errors, groups.calls)
		}
	}
	other := *existing
	other.AttributeGroup = "retired"
	result, _, _ := importGroupCSV(t, "name,slug,sku,attribute_group\nShirt,shirt,S11,apparel\n", &other, &importGroups{})
	if !hasError(result, `product "shirt" has group retired, CSV has "apparel"`) {
		t.Fatalf("errors = %v", result.Errors)
	}
}
