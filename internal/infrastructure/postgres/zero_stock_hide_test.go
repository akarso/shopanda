package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1983: with zero stock display "hide", a product with nothing to sell
// drops out of listings and search (Postgres: at query time; Meilisearch:
// the indexed hidden_zero_stock flag). A product that allows backorders is
// never hidden.
func TestSearch_HideZeroStock(t *testing.T) {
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
	source, err := postgres.NewSearchProductSource(db)
	if err != nil {
		t.Fatalf("NewSearchProductSource: %v", err)
	}
	productRepo, _ := postgres.NewProductRepo(db)
	variantRepo, _ := postgres.NewVariantRepo(db)
	stockRepo, _ := postgres.NewStockRepo(db)
	settings, _ := postgres.NewProductStockSettingsRepo(db)
	cfg := postgres.NewConfigRepo(db)

	mk := func(name string, qty int) string {
		t.Helper()
		p := mustNewProduct(t, name, "zs-"+id.New()[:8])
		p.Status = catalog.StatusActive
		if err := productRepo.Create(ctx, &p); err != nil {
			t.Fatalf("Create product: %v", err)
		}
		v := mustNewVariant(t, p.ID, "ZS-"+id.New()[:8])
		if err := variantRepo.Create(ctx, &v); err != nil {
			t.Fatalf("Create variant: %v", err)
		}
		entry, err := inventory.NewStockEntry(v.ID, qty)
		if err != nil {
			t.Fatalf("NewStockEntry: %v", err)
		}
		if err := stockRepo.SetStock(ctx, &entry); err != nil {
			t.Fatalf("SetStock: %v", err)
		}
		return p.ID
	}
	empty := mk("Zero Stock Empty", 0)
	stocked := mk("Zero Stock Stocked", 4)
	backorder := mk("Zero Stock Backorder", 0)
	if err := settings.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: backorder, Backorders: inventory.BackorderAllow}); err != nil {
		t.Fatalf("save backorder: %v", err)
	}

	found := func() map[string]bool {
		t.Helper()
		res, err := engine.Search(ctx, search.SearchQuery{
			Filters: map[string]interface{}{search.FilterHideZeroStock: true},
			Limit:   50,
		})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		out := map[string]bool{}
		for _, p := range res.Products {
			out[p.ID] = true
		}
		return out
	}
	indexedHidden := func() map[string]bool {
		t.Helper()
		ps, err := source.ListByIDs(ctx, []string{empty, stocked, backorder})
		if err != nil {
			t.Fatalf("ListByIDs: %v", err)
		}
		out := map[string]bool{}
		for _, p := range ps {
			out[p.ID] = p.HiddenAtZeroStock
		}
		return out
	}

	if got := found(); !got[empty] || !got[stocked] || !got[backorder] {
		t.Fatalf("default (out_of_stock): want all three listed, got %v", got)
	}
	if err := cfg.Set(ctx, inventory.ConfigKeyZeroStockDisplay, "hide"); err != nil {
		t.Fatalf("config set: %v", err)
	}
	if got := found(); got[empty] || !got[stocked] || !got[backorder] {
		t.Fatalf("shop hide: want empty hidden, others listed, got %v", got)
	}
	if h := indexedHidden(); !h[empty] || h[stocked] || h[backorder] {
		t.Fatalf("index flag: want only empty hidden, got %v", h)
	}
	if err := settings.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: empty, ZeroStockDisplay: inventory.ZeroStockShowZero}); err != nil {
		t.Fatalf("save show_zero: %v", err)
	}
	if got := found(); !got[empty] {
		t.Fatalf("product show_zero overrides shop hide: want listed, got %v", got)
	}
	hidden, err := settings.HiddenAtZeroStock(ctx, []string{empty, stocked, backorder})
	if err != nil {
		t.Fatalf("HiddenAtZeroStock: %v", err)
	}
	if len(hidden) != 0 {
		t.Fatalf("HiddenAtZeroStock = %v, want none", hidden)
	}
}
