package postgres_test

import (
	"context"
	"sort"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918: the grid picker's sku, name and category filters, and Count with
// the same filter (Offset and Limit ignored).
func TestProductRepo_GridFiltersAndCount(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]

	mk := func(name string, skus ...string) catalog.Product {
		t.Helper()
		p := mustNewProduct(t, name+" "+tag, "grid-"+tag+"-"+id.New()[:6])
		if err := products.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		for _, sku := range skus {
			v := mustNewVariant(t, p.ID, sku+"-"+tag)
			if err := variants.Create(ctx, &v); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	redMug := mk("Red Mug", "MUG-R")
	blueMug := mk("Blue Mug", "MUG-B", "MUG-B2")
	shirt := mk("Shirt 100%", "SHIRT")

	catID := "cat-" + tag
	mustExec(t, db, "INSERT INTO categories (id, parent_id, name, slug, position, meta, created_at, updated_at) VALUES ($1, NULL, $1, $1, 0, '{}'::jsonb, now(), now())", catID)
	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM product_categories WHERE category_id = $1", catID)
		mustExec(t, db, "DELETE FROM categories WHERE id = $1", catID)
	})
	if err := products.AssignCategory(ctx, redMug.ID, catID); err != nil {
		t.Fatal(err)
	}

	names := func(f catalog.ListFilter) []string {
		t.Helper()
		f.IncludeNonActive = true
		f.Limit = 100
		got, err := products.List(ctx, f)
		if err != nil {
			t.Fatalf("List(%+v): %v", f, err)
		}
		var out []string
		for _, p := range got {
			out = append(out, p.ID)
		}
		sort.Strings(out)
		n, err := products.Count(ctx, f)
		if err != nil {
			t.Fatalf("Count(%+v): %v", f, err)
		}
		if n != len(out) {
			t.Fatalf("Count(%+v) = %d, List returned %d", f, n, len(out))
		}
		return out
	}
	ids := func(ps ...catalog.Product) []string {
		var out []string
		for _, p := range ps {
			out = append(out, p.ID)
		}
		sort.Strings(out)
		return out
	}
	eq := func(label string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	eq("sku mug-b2", names(catalog.ListFilter{SKU: "mug-b2-" + tag}), ids(blueMug))
	eq("sku MUG", names(catalog.ListFilter{SKU: "MUG-", Name: tag}), ids(redMug, blueMug))
	eq("name mug", names(catalog.ListFilter{Name: "mug " + tag}), ids(redMug, blueMug))
	eq("name with %", names(catalog.ListFilter{Name: "100% " + tag}), ids(shirt))
	eq("name literal %", names(catalog.ListFilter{Name: "%" + tag}), nil)
	eq("in category", names(catalog.ListFilter{CategoryID: catID}), ids(redMug))
	eq("not in category", names(catalog.ListFilter{NotInCategoryID: catID, Name: tag}), ids(blueMug, shirt))
	eq("in category + sku", names(catalog.ListFilter{CategoryID: catID, SKU: "MUG-B"}), nil)

	n, err := products.Count(ctx, catalog.ListFilter{Name: tag, IncludeNonActive: true, Offset: 2, Limit: 1})
	if err != nil || n != 3 {
		t.Fatalf("Count ignores paging: %d, %v; want 3", n, err)
	}
	if _, err := products.Count(ctx, catalog.ListFilter{Type: catalog.Type("bogus")}); err == nil {
		t.Fatal("Count must refuse an unknown type")
	}
}

// PR-1947: Types keeps products of any listed type, in List and Count.
func TestProductRepo_TypesFilter(t *testing.T) {
	db := testDB(t)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	mk := func(typ catalog.Type) catalog.Product {
		t.Helper()
		p := mustNewProduct(t, "Types "+tag+" "+string(typ), "types-"+tag+"-"+string(typ))
		p.Type = typ
		if err := products.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	simple := mk(catalog.TypeSimple)
	virtual := mk(catalog.TypeVirtual)
	mk(catalog.TypeBundle)

	f := catalog.ListFilter{Name: tag, IncludeNonActive: true, Limit: 100, Types: []catalog.Type{catalog.TypeSimple, catalog.TypeVirtual}}
	got, err := products.List(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	var gotIDs []string
	for _, p := range got {
		gotIDs = append(gotIDs, p.ID)
	}
	sort.Strings(gotIDs)
	want := []string{simple.ID, virtual.ID}
	sort.Strings(want)
	if len(gotIDs) != 2 || gotIDs[0] != want[0] || gotIDs[1] != want[1] {
		t.Fatalf("List Types = %v, want %v", gotIDs, want)
	}
	if n, err := products.Count(ctx, f); err != nil || n != 2 {
		t.Fatalf("Count Types = %d, %v; want 2", n, err)
	}
	if _, err := products.List(ctx, catalog.ListFilter{Limit: 1, Types: []catalog.Type{"bogus"}}); err == nil {
		t.Fatal("List must refuse an unknown type in Types")
	}
}
