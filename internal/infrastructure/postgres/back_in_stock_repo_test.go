package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1984: subscriptions are claimed once, only when the product has stock
// again; a released claim can be claimed again; open subscriptions are
// unique per product and address.
func TestBackInStockRepo_Lifecycle(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	t.Cleanup(func() {
		db.Exec("DELETE FROM back_in_stock_subscriptions")
		db.Exec("DELETE FROM product_stock_settings")
		db.Exec("DELETE FROM stock")
	})
	repo, err := postgres.NewBackInStockRepo(db)
	if err != nil {
		t.Fatalf("NewBackInStockRepo: %v", err)
	}
	stockRepo, _ := postgres.NewStockRepo(db)
	vid := seedVariant(t, db)
	var pid string
	if err := db.QueryRow("SELECT product_id FROM variants WHERE id = $1", vid).Scan(&pid); err != nil {
		t.Fatalf("product id: %v", err)
	}
	if _, err := db.Exec("UPDATE products SET status = 'active' WHERE id = $1", pid); err != nil {
		t.Fatalf("activate: %v", err)
	}
	seedStock(t, stockRepo, vid, 0)
	now := time.Now().UTC()

	sub := inventory.BackInStockSubscription{ID: id.New(), ProductID: pid, Email: "a@example.test", Status: inventory.SubscriptionPending, ConsentText: "ok", CreatedAt: now}
	if existing, err := repo.CreateBackInStockSubscription(ctx, sub); err != nil || existing != nil {
		t.Fatalf("create: existing=%v err=%v", existing, err)
	}
	dup := sub
	dup.ID = id.New()
	existing, err := repo.CreateBackInStockSubscription(ctx, dup)
	if err != nil || existing == nil || existing.ID != sub.ID {
		t.Fatalf("duplicate: want existing %s, got %v err=%v", sub.ID, existing, err)
	}
	if w, _ := repo.CountBackInStockWaiting(ctx, pid); w.Pending != 1 || w.Confirmed != 0 {
		t.Fatalf("waiting = %+v", w)
	}
	if ok, err := repo.ConfirmBackInStockSubscription(ctx, sub.ID, now); err != nil || !ok {
		t.Fatalf("confirm: %v %v", ok, err)
	}
	if ok, _ := repo.ConfirmBackInStockSubscription(ctx, sub.ID, now); ok {
		t.Fatal("second confirm: want false")
	}
	if got, _ := repo.ClaimBackInStockReady(ctx, "", 10, now); len(got) != 0 {
		t.Fatalf("no stock: claimed %d", len(got))
	}
	seedStock(t, stockRepo, vid, 3)
	got, err := repo.ClaimBackInStockReady(ctx, pid, 10, now)
	if err != nil || len(got) != 1 || got[0].Email != "a@example.test" {
		t.Fatalf("claim: %v %v", got, err)
	}
	if again, _ := repo.ClaimBackInStockReady(ctx, "", 10, now); len(again) != 0 {
		t.Fatalf("claimed twice: %v", again)
	}
	if err := repo.ReleaseBackInStockClaim(ctx, sub.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if again, _ := repo.ClaimBackInStockReady(ctx, "", 10, now); len(again) != 1 {
		t.Fatalf("after release: claimed %d, want 1", len(again))
	}
	// Notified is done: a new sign-up for the same address is allowed.
	fresh := sub
	fresh.ID = id.New()
	if existing, err := repo.CreateBackInStockSubscription(ctx, fresh); err != nil || existing != nil {
		t.Fatalf("new after notified: existing=%v err=%v", existing, err)
	}
	if ok, _ := repo.UnsubscribeBackInStock(ctx, fresh.ID, now); !ok {
		t.Fatal("unsubscribe: want true")
	}
	if n, _ := repo.CountBackInStockSince(ctx, "a@example.test", now.Add(-time.Hour)); n != 2 {
		t.Fatalf("since = %d, want 2", n)
	}
	found, _ := repo.FindBackInStockSubscription(ctx, fresh.ID)
	if found == nil || found.Status != inventory.SubscriptionUnsubscribed {
		t.Fatalf("find = %+v", found)
	}
}

// PR-1984: the product "off" switch is stored with the other rules.
func TestProductStockSettings_BackInStockOff(t *testing.T) {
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
	if err := repo.SaveProductStockSettings(ctx, inventory.ProductStockSettings{ProductID: pid, BackInStock: inventory.BackInStockOff}); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := repo.GetProductStockSettings(ctx, pid)
	if err != nil || got.BackInStock != inventory.BackInStockOff {
		t.Fatalf("get = %+v, %v", got, err)
	}
}
