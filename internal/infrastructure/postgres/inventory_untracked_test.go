package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1982c: in the inventory grid a variant whose stock is not tracked has
// only the untracked status: it is left out of the other status filters,
// sorts after in stock, and follows the product choice over the shop
// default. Dynamic-stock bundles are never untracked. The dashboard
// low-stock count skips untracked variants.
func TestInventoryGrid_Untracked(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureVariantsTable(t, db)
	ctx := context.Background()
	t.Cleanup(func() {
		db.Exec("DELETE FROM product_stock_settings")
		db.Exec("DELETE FROM config WHERE key = $1", inventory.ConfigKeyTrackStock)
	})
	repo, _ := postgres.NewStockRepo(db)
	settings, _ := postgres.NewProductStockSettingsRepo(db)
	cfg := postgres.NewConfigRepo(db)
	stats, err := postgres.NewStatsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	tag := id.New()[:8]
	productOf := func(vid string) string {
		t.Helper()
		var pid string
		if err := db.QueryRow("SELECT product_id FROM variants WHERE id = $1", vid).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		return pid
	}
	track := func(vid string, mode inventory.TrackStockMode) {
		t.Helper()
		if err := settings.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: productOf(vid), TrackStock: mode}); err != nil {
			t.Fatal(err)
		}
	}
	low := gridVariant(t, db, "Low "+tag, "UA-"+tag, "", catalog.TypeSimple, "")     // 3: low
	full := gridVariant(t, db, "Full "+tag, "UB-"+tag, "", catalog.TypeSimple, "")   // 50: in stock
	empty := gridVariant(t, db, "Empty "+tag, "UC-"+tag, "", catalog.TypeSimple, "") // 0, untracked
	owed := gridVariant(t, db, "Owed "+tag, "UD-"+tag, "", catalog.TypeSimple, "")   // -2, untracked
	little := gridVariant(t, db, "Few "+tag, "UE-"+tag, "", catalog.TypeSimple, "")  // 3, untracked
	plenty := gridVariant(t, db, "Many "+tag, "UF-"+tag, "", catalog.TypeSimple, "") // 50, untracked
	kit := gridVariant(t, db, "Kit "+tag, "UG-"+tag, "", catalog.TypeBundle, "")     // dynamic bundle, 0
	mustExec(t, db, "UPDATE products SET stock_mode = 'dynamic' WHERE id = $1", productOf(kit))
	group := gridVariant(t, db, "Group "+tag, "UH-"+tag, "", catalog.TypeGrouped, "") // grouped, 0
	setStockRow(t, db, low, 3)
	setStockRow(t, db, full, 50)
	setStockRow(t, db, owed, -2)
	setStockRow(t, db, little, 3)
	setStockRow(t, db, plenty, 50)
	for _, v := range []string{empty, owed, little, plenty, kit, group} {
		track(v, inventory.TrackStockOff)
	}

	list := func(f inventory.InventoryGridFilter) []inventory.InventoryListItem {
		t.Helper()
		f.SKU, f.LowThreshold, f.Limit = tag, 10, 100
		items, err := repo.ListInventoryGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListInventoryGrid(%+v): %v", f, err)
		}
		if n, err := repo.CountInventoryGrid(ctx, f); err != nil || n != len(items) {
			t.Fatalf("Count(%+v) = %d, %v; List = %d", f, n, err, len(items))
		}
		return items
	}
	ids := func(items []inventory.InventoryListItem) []string {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it.VariantID
		}
		return out
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	all := list(inventory.InventoryGridFilter{})
	flags := map[string]bool{}
	for _, it := range all {
		flags[it.VariantID] = it.Untracked
	}
	for v, want := range map[string]bool{low: false, full: false, empty: true, owed: true, little: true, plenty: true, kit: false, group: false} {
		if flags[v] != want {
			t.Fatalf("Untracked[%s] = %v, want %v (all %+v)", v, flags[v], want, all)
		}
	}
	eq("untracked", ids(list(inventory.InventoryGridFilter{Status: inventory.StockStatusUntracked})), empty, owed, little, plenty)
	eq("backorder", ids(list(inventory.InventoryGridFilter{Status: inventory.StockStatusBackorder})))
	eq("out", ids(list(inventory.InventoryGridFilter{Status: inventory.StockStatusOut})), kit, group)
	eq("low", ids(list(inventory.InventoryGridFilter{Status: inventory.StockStatusLow})), low)
	eq("in stock", ids(list(inventory.InventoryGridFilter{Status: inventory.StockStatusInStock})), full)
	byStatus := ids(list(inventory.InventoryGridFilter{Sort: inventory.SortStatus}))
	eq("by status head", byStatus[2:4], low, full)
	if got := ids(list(inventory.InventoryGridFilter{Sort: inventory.SortStatus, Desc: true})); len(got) != 8 || !flags[got[0]] || !flags[got[3]] || got[4] != full || got[5] != low {
		t.Fatalf("by status desc = %v", got)
	}

	// The shop default: off makes every tracked simple product untracked,
	// a product "on" stays tracked, the dynamic bundle never is.
	track(low, inventory.TrackStockOn)
	if err := cfg.Set(ctx, inventory.ConfigKeyTrackStock, "off"); err != nil {
		t.Fatal(err)
	}
	eq("shop off", ids(list(inventory.InventoryGridFilter{Status: inventory.StockStatusUntracked})), full, empty, owed, little, plenty)
	if err := cfg.Set(ctx, inventory.ConfigKeyTrackStock, "on"); err != nil {
		t.Fatal(err)
	}

	lowCount := func() int {
		t.Helper()
		s, err := stats.GetDashboardStats(ctx, time.Now().Add(-time.Hour), 10, 1)
		if err != nil {
			t.Fatal(err)
		}
		return s.LowStockCount
	}
	before := lowCount()
	track(little, inventory.TrackStockInherit)
	if got := lowCount(); got != before+1 {
		t.Fatalf("low stock count = %d, want %d once the 3-unit variant is tracked", got, before+1)
	}
	track(little, inventory.TrackStockOff)
	track(low, inventory.TrackStockOff)
	if got := lowCount(); got != before-1 {
		t.Fatalf("low stock count = %d, want %d once the tracked low variant is untracked", got, before-1)
	}
}
