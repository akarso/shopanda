package postgres_test

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1983d: the product list stock filter puts each product in one state
// (in stock, out, backorder, not tracked), grouped products in none, with
// Count agreeing; the shop backorder and tracking defaults apply.
func TestProductRepo_StockFilter(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	cleanup := func() {
		for _, stmt := range []string{
			"DELETE FROM stock",
			"DELETE FROM bundle_components",
			"DELETE FROM product_stock_settings",
			"DELETE FROM variants",
			"DELETE FROM products",
			"DELETE FROM config WHERE key LIKE 'inventory.%'",
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("cleanup %q: %v", stmt, err)
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	products, _ := postgres.NewProductRepo(db)
	variantRepo, _ := postgres.NewVariantRepo(db)
	components, _ := postgres.NewBundleComponentRepo(db)
	settings, _ := postgres.NewProductStockSettingsRepo(db)
	cfg := postgres.NewConfigRepo(db)

	// qty nil = a variant without a stock row; noVariant = no variant.
	const noVariant = -999
	mk := func(name string, typ catalog.Type, mode catalog.StockMode, qty *int, own inventory.ProductStockSettings) string {
		t.Helper()
		p := mustNewProduct(t, name, "sf-"+id.New()[:8])
		p.Type = typ
		p.StockMode = mode
		p.Status = catalog.StatusActive
		if err := products.Create(ctx, &p); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		if qty == nil || *qty != noVariant {
			v := mustNewVariant(t, p.ID, "SF-"+id.New()[:8])
			if err := variantRepo.Create(ctx, &v); err != nil {
				t.Fatalf("Create variant %s: %v", name, err)
			}
			if qty != nil {
				mustExec(t, db, "INSERT INTO stock (variant_id, quantity) VALUES ($1, $2)", v.ID, *qty)
			}
		}
		if own != (inventory.ProductStockSettings{}) {
			own.ProductID = p.ID
			if err := settings.SaveProductStockSettings(ctx, own); err != nil {
				t.Fatalf("settings %s: %v", name, err)
			}
		}
		return name
	}
	n := func(v int) *int { return &v }
	simple, fixed := catalog.TypeSimple, catalog.StockModeFixed
	limit := 3
	allow := inventory.ProductStockSettings{Backorders: inventory.BackorderAllow}
	mk("Stocked", simple, fixed, n(5), inventory.ProductStockSettings{})
	mk("Empty", simple, fixed, n(0), inventory.ProductStockSettings{})
	mk("NoRow", simple, fixed, nil, inventory.ProductStockSettings{})
	mk("Backorder", simple, fixed, n(-2), allow)
	mk("BackorderNoRow", simple, fixed, nil, allow)
	mk("AtLimit", simple, fixed, n(-3), inventory.ProductStockSettings{Backorders: inventory.BackorderAllow, BackorderLimit: &limit})
	mk("Untracked", simple, fixed, n(0), inventory.ProductStockSettings{TrackStock: inventory.TrackStockOff})
	mk("UntrackedStocked", simple, fixed, n(9), inventory.ProductStockSettings{TrackStock: inventory.TrackStockOff})
	mk("Virtual", catalog.TypeVirtual, fixed, n(1), inventory.ProductStockSettings{})
	mk("Grouped", catalog.TypeGrouped, fixed, n(4), inventory.ProductStockSettings{})
	mk("Bare", simple, fixed, n(noVariant), allow)
	mk("BareUntracked", simple, fixed, n(noVariant), inventory.ProductStockSettings{TrackStock: inventory.TrackStockOff})
	idOf := map[string]string{}
	all, err := products.List(ctx, catalog.ListFilter{IncludeNonActive: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		idOf[p.Name] = p.ID
	}
	bundle := func(name, leaf string) {
		t.Helper()
		mk(name, catalog.TypeBundle, catalog.StockModeDynamic, n(0), allow)
		all, _ := products.List(ctx, catalog.ListFilter{IncludeNonActive: true, Limit: 100})
		for _, p := range all {
			idOf[p.Name] = p.ID
		}
		link, err := catalog.NewBundleComponent(idOf[name], idOf[leaf], 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := components.Upsert(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	bundle("KitStocked", "Stocked")
	bundle("KitEmpty", "Empty")

	list := func(f catalog.StockFilter) []string {
		t.Helper()
		filter := catalog.ListFilter{IncludeNonActive: true, Limit: 100, Stock: f}
		got, err := products.List(ctx, filter)
		if err != nil {
			t.Fatalf("List %q: %v", f, err)
		}
		names := make([]string, len(got))
		for i, p := range got {
			names[i] = p.Name
		}
		sort.Strings(names)
		count, err := products.Count(ctx, filter)
		if err != nil || count != len(names) {
			t.Fatalf("Count %q = %d, %v; list %d", f, count, err, len(names))
		}
		return names
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		sort.Strings(want)
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", label, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", label, got, want)
			}
		}
	}
	eq("in stock", list(catalog.StockFilterInStock), "Stocked", "Virtual", "KitStocked")
	eq("out", list(catalog.StockFilterOut), "Empty", "NoRow", "AtLimit", "KitEmpty", "Bare")
	eq("backorder", list(catalog.StockFilterBackorder), "Backorder", "BackorderNoRow")
	eq("untracked", list(catalog.StockFilterUntracked), "Untracked", "UntrackedStocked", "BareUntracked")
	if got := list(""); len(got) != 14 {
		t.Fatalf("no filter: %v", got)
	}

	// Shop defaults: backorders allowed, then tracking off.
	if err := cfg.Set(ctx, inventory.ConfigKeyBackorders, string(inventory.BackorderAllow)); err != nil {
		t.Fatal(err)
	}
	eq("shop allow: backorder", list(catalog.StockFilterBackorder), "Empty", "NoRow", "Backorder", "BackorderNoRow")
	eq("shop allow: out", list(catalog.StockFilterOut), "AtLimit", "KitEmpty", "Bare")
	if err := cfg.Set(ctx, inventory.ConfigKeyTrackStock, string(inventory.TrackStockOff)); err != nil {
		t.Fatal(err)
	}
	eq("shop off: untracked", list(catalog.StockFilterUntracked),
		"Stocked", "Empty", "NoRow", "Backorder", "BackorderNoRow", "AtLimit", "Untracked", "UntrackedStocked", "Virtual", "Bare", "BareUntracked")
	eq("shop off: in stock", list(catalog.StockFilterInStock), "KitStocked", "KitEmpty")

	_, listErr := products.List(ctx, catalog.ListFilter{Limit: 10, Stock: "low"})
	_, countErr := products.Count(ctx, catalog.ListFilter{Stock: "low"})
	for _, err := range []error{listErr, countErr} {
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != apperror.CodeValidation {
			t.Fatalf("unknown stock state: err %v, want a validation error", err)
		}
	}
}
