package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
)

// PR-1982: a variant at zero stock counts as sellable for visibility when
// the product (or the shop) allows backorders and the floor is not reached.
func TestVisibilityFacts_QuantityPositiveFollowsBackorders(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	t.Cleanup(func() {
		db.Exec("DELETE FROM stock")
		db.Exec("DELETE FROM config WHERE key = $1", inventory.ConfigKeyBackorders)
	})

	vid := seedVariant(t, db)
	var pid string
	if err := db.QueryRow("SELECT product_id FROM variants WHERE id = $1", vid).Scan(&pid); err != nil {
		t.Fatalf("product id: %v", err)
	}
	stockRepo, _ := postgres.NewStockRepo(db)
	seedStock(t, stockRepo, vid, 0)
	facts, err := postgres.NewVisibilityFactsRepo(db)
	if err != nil {
		t.Fatalf("NewVisibilityFactsRepo: %v", err)
	}
	settings, _ := postgres.NewProductStockSettingsRepo(db)
	cfg := postgres.NewConfigRepo(db)

	positive := func() bool {
		t.Helper()
		m, err := facts.LoadManyAnyStatus(ctx, []string{pid})
		if err != nil {
			t.Fatalf("LoadManyAnyStatus: %v", err)
		}
		return m[pid].Inputs.QuantityPositive
	}

	if positive() {
		t.Fatal("zero stock, no backorders: want false")
	}
	if err := cfg.Set(ctx, inventory.ConfigKeyBackorders, "allow"); err != nil {
		t.Fatalf("config set: %v", err)
	}
	if !positive() {
		t.Fatal("shop allows backorders: want true")
	}
	if err := settings.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: pid, Backorders: inventory.BackorderRefuse}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if positive() {
		t.Fatal("product refuses: want false")
	}
	limit := 2
	if err := settings.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: pid, BackorderLimit: &limit}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if !positive() {
		t.Fatal("inherit allow, limit 2 at 0: want true")
	}
	mustExec(t, db, "UPDATE stock SET quantity = -2 WHERE variant_id = $1", vid)
	if positive() {
		t.Fatal("limit 2 reached at -2: want false")
	}
	got, err := settings.GetProductStockSettings(ctx, pid)
	if err != nil || got.BackorderLimit == nil || *got.BackorderLimit != 2 || got.Backorders != inventory.BackorderInherit {
		t.Fatalf("GetProductStockSettings = %+v, %v", got, err)
	}
}
