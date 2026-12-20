package postgres_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1983b: the in_stock filter keeps products with stock above zero or
// without stock tracking, and leaves out empty and backorder-only ones; the
// total and the facet counts follow it. Only true filters.
func TestSearch_InStockFilter(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	t.Cleanup(func() {
		for _, stmt := range []string{
			"DELETE FROM product_stock_settings",
			"DELETE FROM stock",
			"DELETE FROM variants",
			"DELETE FROM products",
			"DELETE FROM config WHERE key LIKE 'inventory.%'",
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("cleanup %q: %v", stmt, err)
			}
		}
	})
	engine, _ := postgres.NewSearchEngine(db)
	productRepo, _ := postgres.NewProductRepo(db)
	variantRepo, _ := postgres.NewVariantRepo(db)
	stockRepo, _ := postgres.NewStockRepo(db)
	settings, _ := postgres.NewProductStockSettingsRepo(db)

	mk := func(name, colour string, qty int, own inventory.ProductStockSettings) string {
		t.Helper()
		p := mustNewProduct(t, name, "is-"+id.New()[:8])
		p.Status = catalog.StatusActive
		p.Attributes = map[string]interface{}{"colour": colour}
		if err := productRepo.Create(ctx, &p); err != nil {
			t.Fatalf("Create product: %v", err)
		}
		v := mustNewVariant(t, p.ID, "IS-"+id.New()[:8])
		if err := variantRepo.Create(ctx, &v); err != nil {
			t.Fatalf("Create variant: %v", err)
		}
		entry, _ := inventory.NewStockEntry(v.ID, qty)
		if err := stockRepo.SetStock(ctx, &entry); err != nil {
			t.Fatalf("SetStock: %v", err)
		}
		if own != (inventory.ProductStockSettings{}) {
			own.ProductID = p.ID
			if err := settings.SaveProductStockSettings(ctx, own); err != nil {
				t.Fatalf("save settings: %v", err)
			}
		}
		return p.ID
	}
	stocked := mk("In Stock Stocked", "red", 4, inventory.ProductStockSettings{})
	empty := mk("In Stock Empty", "red", 0, inventory.ProductStockSettings{})
	backorder := mk("In Stock Backorder", "red", 0, inventory.ProductStockSettings{Backorders: inventory.BackorderAllow})
	untracked := mk("In Stock Untracked", "blue", 0, inventory.ProductStockSettings{TrackStock: inventory.TrackStockOff})

	run := func(filter interface{}) (map[string]bool, int, string) {
		t.Helper()
		q := search.SearchQuery{FacetAttributes: []string{"colour"}, Limit: 50}
		if filter != nil {
			q.Filters = map[string]interface{}{search.FilterInStock: filter}
		}
		res, err := engine.Search(ctx, q)
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		got := map[string]bool{}
		for _, p := range res.Products {
			got[p.ID] = p.InStock
		}
		return got, res.Total, fmt.Sprint(res.Facets["colour"])
	}

	got, total, facets := run(true)
	if len(got) != 2 || !got[stocked] || !got[untracked] || total != 2 {
		t.Fatalf("in stock only: got %v total %d", got, total)
	}
	if facets != "[{blue 1} {red 1}]" && facets != "[{red 1} {blue 1}]" {
		t.Fatalf("facets = %s", facets)
	}
	for _, off := range []interface{}{nil, false, "0"} {
		got, total, facets = run(off)
		if len(got) != 4 || total != 4 || got[empty] || got[backorder] || !got[stocked] {
			t.Fatalf("filter %v: got %v total %d", off, got, total)
		}
		if facets != "[{red 3} {blue 1}]" {
			t.Fatalf("filter %v: facets = %s", off, facets)
		}
	}
	if got, _, _ := run("1"); len(got) != 2 {
		t.Fatalf(`"1": got %v`, got)
	}
}
