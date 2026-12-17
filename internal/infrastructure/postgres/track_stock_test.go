package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1982b: a product whose stock is not tracked is in stock for search
// and sellable for visibility at any quantity; the product choice wins
// over the shop default; an untracked leaf does not keep a dynamic bundle
// out of stock; a product without variants is not in stock.
func TestTrackStock_SearchAndVisibility(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanup := func() {
		for _, stmt := range []string{
			"DELETE FROM stock",
			"DELETE FROM bundle_components",
			"DELETE FROM product_stock_settings",
			"DELETE FROM variants",
			"DELETE FROM products",
			"DELETE FROM config WHERE key IN ('" + inventory.ConfigKeyTrackStock + "', '" + inventory.ConfigKeyZeroStockDisplay + "')",
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("cleanup %q: %v", stmt, err)
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	ctx := context.Background()

	productRepo, _ := postgres.NewProductRepo(db)
	variantRepo, _ := postgres.NewVariantRepo(db)
	stockRepo, _ := postgres.NewStockRepo(db)
	componentRepo, _ := postgres.NewBundleComponentRepo(db)
	settings, _ := postgres.NewProductStockSettingsRepo(db)
	cfg := postgres.NewConfigRepo(db)
	source, _ := postgres.NewSearchProductSource(db)
	facts, err := postgres.NewVisibilityFactsRepo(db)
	if err != nil {
		t.Fatalf("NewVisibilityFactsRepo: %v", err)
	}

	create := func(name string, typ catalog.Type, mode catalog.StockMode, withVariant bool) (catalog.Product, string) {
		t.Helper()
		p := mustNewProduct(t, name, "pr1982b-"+id.New()[:8])
		p.Status = catalog.StatusActive
		p.Type = typ
		p.StockMode = mode
		if err := productRepo.Create(ctx, &p); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		if !withVariant {
			return p, ""
		}
		v := mustNewVariant(t, p.ID, "SKU-1982b-"+id.New()[:8])
		if err := variantRepo.Create(ctx, &v); err != nil {
			t.Fatalf("Create variant %s: %v", name, err)
		}
		e, _ := inventory.NewStockEntry(v.ID, 0)
		if err := stockRepo.SetStock(ctx, &e); err != nil {
			t.Fatalf("SetStock %s: %v", name, err)
		}
		return p, v.ID
	}
	plain, _ := create("Plain", catalog.TypeSimple, catalog.StockModeFixed, true)
	bare, _ := create("Bare", catalog.TypeSimple, catalog.StockModeFixed, false)
	leaf, _ := create("Leaf", catalog.TypeSimple, catalog.StockModeFixed, true)
	kit, _ := create("Kit", catalog.TypeBundle, catalog.StockModeDynamic, true)
	link, err := catalog.NewBundleComponent(kit.ID, leaf.ID, 2)
	if err != nil {
		t.Fatalf("NewBundleComponent: %v", err)
	}
	if err := componentRepo.Upsert(ctx, link); err != nil {
		t.Fatalf("Upsert component: %v", err)
	}
	ids := []string{plain.ID, bare.ID, leaf.ID, kit.ID}

	type state struct{ inStock, hidden, sellable bool }
	read := func() map[string]state {
		t.Helper()
		docs, err := source.ListByIDs(ctx, ids)
		if err != nil {
			t.Fatalf("ListByIDs: %v", err)
		}
		m, err := facts.LoadManyAnyStatus(ctx, ids)
		if err != nil {
			t.Fatalf("LoadManyAnyStatus: %v", err)
		}
		out := map[string]state{}
		for _, d := range docs {
			out[d.ID] = state{inStock: d.InStock, hidden: d.HiddenAtZeroStock, sellable: m[d.ID].Inputs.QuantityPositive}
		}
		return out
	}
	want := func(label string, id string, w state) {
		t.Helper()
		if got := read()[id]; got != w {
			t.Errorf("%s: %+v, want %+v", label, got, w)
		}
	}
	save := func(pid string, mode inventory.TrackStockMode) {
		t.Helper()
		if err := settings.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: pid, TrackStock: mode}); err != nil {
			t.Fatalf("save %s: %v", mode, err)
		}
	}

	if err := cfg.Set(ctx, inventory.ConfigKeyZeroStockDisplay, string(inventory.ZeroStockHide)); err != nil {
		t.Fatalf("config: %v", err)
	}
	want("tracked at 0", plain.ID, state{hidden: true})
	want("kit, tracked leaf at 0", kit.ID, state{hidden: true})

	save(plain.ID, inventory.TrackStockOff)
	want("plain off", plain.ID, state{inStock: true, sellable: true})

	save(leaf.ID, inventory.TrackStockOff)
	want("kit, untracked leaf", kit.ID, state{inStock: true, sellable: true})

	save(plain.ID, inventory.TrackStockInherit)
	save(leaf.ID, inventory.TrackStockInherit)
	if err := cfg.Set(ctx, inventory.ConfigKeyTrackStock, string(inventory.TrackStockOff)); err != nil {
		t.Fatalf("config: %v", err)
	}
	want("shop off, plain inherits", plain.ID, state{inStock: true, sellable: true})
	want("shop off, kit leaf inherits", kit.ID, state{inStock: true, sellable: true})
	want("shop off, no variant", bare.ID, state{hidden: true})

	save(plain.ID, inventory.TrackStockOn)
	want("product on over shop off", plain.ID, state{hidden: true})

	if err := cfg.Set(ctx, inventory.ConfigKeyTrackStock, string(inventory.TrackStockOn)); err != nil {
		t.Fatalf("config: %v", err)
	}
	want("shop on", leaf.ID, state{hidden: true})
}

func TestProductStockSettingsRepo_TrackStock(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	t.Cleanup(func() { db.Exec("DELETE FROM product_stock_settings") })
	vid := seedVariant(t, db)
	var pid string
	if err := db.QueryRow("SELECT product_id FROM variants WHERE id = $1", vid).Scan(&pid); err != nil {
		t.Fatalf("product id: %v", err)
	}
	repo, _ := postgres.NewProductStockSettingsRepo(db)

	for _, mode := range []inventory.TrackStockMode{inventory.TrackStockOff, inventory.TrackStockOn, inventory.TrackStockInherit} {
		if err := repo.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: pid, TrackStock: mode, BackInStock: inventory.BackInStockOff}); err != nil {
			t.Fatalf("save %q: %v", mode, err)
		}
		got, err := repo.GetProductStockSettings(ctx, pid)
		if err != nil || got.TrackStock != mode || got.BackInStock != inventory.BackInStockOff {
			t.Fatalf("get after %q = %+v, %v", mode, got, err)
		}
		list, err := repo.ListProductStockSettings(ctx, []string{pid})
		if err != nil || list[pid].TrackStock != mode {
			t.Fatalf("list after %q = %+v, %v", mode, list, err)
		}
	}
	var stored *string
	if err := db.QueryRow("SELECT track_stock FROM product_stock_settings WHERE product_id = $1", pid).Scan(&stored); err != nil || stored != nil {
		t.Fatalf("inherit stored = %v, %v; want NULL", stored, err)
	}
	if err := repo.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: pid, TrackStock: "maybe"}); err == nil {
		t.Fatal("unknown mode saved")
	}
	if _, err := db.Exec("UPDATE product_stock_settings SET track_stock = 'maybe' WHERE product_id = $1", pid); err == nil {
		t.Fatal("check constraint: unknown mode stored")
	}
}
