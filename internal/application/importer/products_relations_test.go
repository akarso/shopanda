package importer_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type memRelations struct {
	stored   map[string][]string // productID|kind → ids
	replaced map[string][]string
}

func relKey(productID string, kind catalog.RelationKind) string {
	return productID + "|" + string(kind)
}

func (m *memRelations) ListRelated(_ context.Context, productID string, kind catalog.RelationKind) ([]string, error) {
	return m.stored[relKey(productID, kind)], nil
}

func (m *memRelations) ReplaceRelated(_ context.Context, productID string, kind catalog.RelationKind, ids []string) error {
	if m.replaced == nil {
		m.replaced = map[string][]string{}
	}
	m.replaced[relKey(productID, kind)] = ids
	return nil
}

func importRelationsCSV(t *testing.T, csv string, shop []*catalog.Product, rels *memRelations) (*importer.Result, *mockProductRepo) {
	t.Helper()
	prodRepo := &mockProductRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		for _, p := range shop {
			if p.Slug == slug {
				return p, nil
			}
		}
		return nil, nil
	}}
	imp := importer.NewProductImporter(prodRepo, &mockVariantRepo{}, nil)
	if rels != nil {
		imp = imp.WithRelations(rels)
	}
	result, err := imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result, prodRepo
}

func createdIDs(repo *mockProductRepo) map[string]string {
	out := map[string]string{}
	for _, p := range repo.products {
		out[p.Slug] = p.ID
	}
	return out
}

var saucer = &catalog.Product{ID: "p-saucer", Name: "Saucer", Slug: "saucer", Type: catalog.TypeSimple, Status: catalog.StatusDraft}

// PR-2132: upsells and cross_sells (product slugs separated by |) set the
// related products of a new product, in order. A slug may name a product
// already in the shop or one created later in the same file.
func TestImport_RelationColumnsOnCreate(t *testing.T) {
	csv := "name,slug,sku,upsells,cross_sells\n" +
		"Mug,mug,MUG-S,\"cup | saucer\",saucer\n" +
		"Mug,mug,MUG-L,cup|saucer,saucer\n" +
		"Cup,cup,CUP-1,,\n"
	rels := &memRelations{}
	result, repo := importRelationsCSV(t, csv, []*catalog.Product{saucer}, rels)
	if len(result.Errors) > 0 || result.Products != 2 || result.Variants != 3 {
		t.Fatalf("result = %+v", result)
	}
	ids := createdIDs(repo)
	want := map[string][]string{
		relKey(ids["mug"], catalog.RelationUpsell):    {ids["cup"], "p-saucer"},
		relKey(ids["mug"], catalog.RelationCrossSell): {"p-saucer"},
	}
	if fmt.Sprint(rels.replaced) != fmt.Sprint(want) {
		t.Fatalf("replaced = %v, want %v", rels.replaced, want)
	}
	for _, p := range repo.products {
		if _, ok := p.Attributes["upsells"]; ok {
			t.Fatal("upsells stored as attribute")
		}
	}
}

func TestImport_RelationColumnErrors(t *testing.T) {
	tooMany := make([]string, catalog.MaxRelatedProducts+1)
	shop := []*catalog.Product{saucer}
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("p%d", i)
		shop = append(shop, &catalog.Product{ID: tooMany[i], Slug: tooMany[i]})
	}
	for name, tc := range map[string]struct {
		row, want string
		rels      *memRelations
	}{
		"unknown slug": {"Mug,mug,MUG-1,nope,", `upsells: product "nope" is not in the shop or this file`, &memRelations{}},
		"itself":       {"Mug,mug,MUG-1,,saucer|mug", "cross_sells lists the product itself", &memRelations{}},
		"repeated":     {"Mug,mug,MUG-1,saucer|saucer,", "upsells repeats saucer", &memRelations{}},
		"too many":     {"Mug,mug,MUG-1," + strings.Join(tooMany, "|") + ",", "upsells has 21 products (at most 20)", &memRelations{}},
		"no store":     {"Mug,mug,MUG-1,saucer,", "upsells and cross_sells need the product relations store", nil},
	} {
		t.Run(name, func(t *testing.T) {
			result, repo := importRelationsCSV(t, "name,slug,sku,upsells,cross_sells\n"+tc.row+"\n", shop, tc.rels)
			if !hasError(result, tc.want) || len(repo.products) != 0 {
				t.Fatalf("errors = %v (products %d), want %q", result.Errors, len(repo.products), tc.want)
			}
		})
	}
}

func TestImport_RelationColumnsConflictAcrossRows(t *testing.T) {
	csv := "name,slug,sku,upsells\n" +
		"Mug,mug,MUG-S,saucer\n" +
		"Mug,mug,MUG-L,\n"
	result, repo := importRelationsCSV(t, csv, []*catalog.Product{saucer}, &memRelations{})
	if !hasError(result, `conflicting upsells values for slug "mug"`) || len(repo.products) != 0 {
		t.Fatalf("errors = %v", result.Errors)
	}
}

// A listed product of the same file that fails to import leaves the new
// product without that list and reports it.
func TestImport_RelationToFailedProductReported(t *testing.T) {
	csv := "name,slug,sku,status,upsells\n" +
		"Mug,mug,MUG-1,,cup\n" +
		"Cup,cup,CUP-1,bogus,\n"
	rels := &memRelations{}
	result, repo := importRelationsCSV(t, csv, nil, rels)
	if result.Products != 1 || !hasError(result, `line 2: upsells: product "cup" was not imported; upsells not saved`) || len(rels.replaced) != 0 {
		t.Fatalf("result = %+v, replaced %v, products %v", result, rels.replaced, createdIDs(repo))
	}
}

// Import does not update relations of existing products: the same list (as
// written by export) adds the variant, another list skips the slug.
func TestImport_RelationColumnsExistingProduct(t *testing.T) {
	mug := &catalog.Product{ID: "p-mug", Name: "Mug", Slug: "mug", Type: catalog.TypeSimple, Status: catalog.StatusDraft}
	cup := &catalog.Product{ID: "p-cup", Name: "Cup", Slug: "cup", Type: catalog.TypeSimple, Status: catalog.StatusDraft}
	shop := []*catalog.Product{mug, cup, saucer}
	stored := func() *memRelations {
		return &memRelations{stored: map[string][]string{relKey("p-mug", catalog.RelationUpsell): {"p-cup", "p-saucer"}}}
	}
	header := "name,slug,sku,upsells,cross_sells\n"

	rels := stored()
	result, _ := importRelationsCSV(t, header+"Mug,mug,MUG-XL,cup|saucer,\n", shop, rels)
	if len(result.Errors) > 0 || result.Variants != 1 || len(rels.replaced) != 0 {
		t.Fatalf("same list: result = %+v, replaced %v", result, rels.replaced)
	}
	for _, row := range []string{"Mug,mug,MUG-XL,saucer|cup,", "Mug,mug,MUG-XL,cup|saucer,cup"} {
		rels = stored()
		result, _ = importRelationsCSV(t, header+row+"\n", shop, rels)
		if !hasError(result, "updates via CSV are not supported") || result.Variants != 0 || len(rels.replaced) != 0 {
			t.Fatalf("%s: errors = %v", row, result.Errors)
		}
	}
}
