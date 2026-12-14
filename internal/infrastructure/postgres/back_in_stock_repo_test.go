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

// PR-2125: a subscription keeps its store and language; deleting the store
// leaves the subscription with no store (emails then use the default store).
func TestBackInStockRepo_StoreAndLanguage(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	storeID := "bis-store-" + id.New()[:8]
	mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,'Sklep PL','PLN','PL')", storeID)
	t.Cleanup(func() {
		db.Exec("DELETE FROM back_in_stock_subscriptions")
		db.Exec("DELETE FROM stock")
		db.Exec("DELETE FROM stores WHERE id = $1", storeID)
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
	mustExec(t, db, "UPDATE products SET status = 'active' WHERE id = $1", pid)
	seedStock(t, stockRepo, vid, 0)
	now := time.Now().UTC()

	withStore := inventory.BackInStockSubscription{ID: id.New(), ProductID: pid, Email: "pl@example.test", StoreID: storeID, Language: "pl",
		Status: inventory.SubscriptionConfirmed, ConsentText: "ok", CreatedAt: now, ConfirmedAt: &now}
	plain := inventory.BackInStockSubscription{ID: id.New(), ProductID: pid, Email: "plain@example.test",
		Status: inventory.SubscriptionConfirmed, ConsentText: "ok", CreatedAt: now.Add(time.Second), ConfirmedAt: &now}
	for _, s := range []inventory.BackInStockSubscription{withStore, plain} {
		if _, err := repo.CreateBackInStockSubscription(ctx, s); err != nil {
			t.Fatalf("create: %v", err)
		}
	}
	gone := inventory.BackInStockSubscription{ID: id.New(), ProductID: pid, Email: "gone@example.test", StoreID: "no-such-store",
		Status: inventory.SubscriptionPending, ConsentText: "ok", CreatedAt: now}
	if _, err := repo.CreateBackInStockSubscription(ctx, gone); err != nil {
		t.Fatalf("unknown store must not fail the sign-up: %v", err)
	}
	if g, _ := repo.FindBackInStockSubscription(ctx, gone.ID); g == nil || g.StoreID != "" {
		t.Fatalf("unknown store = %+v, want no store", g)
	}
	got, err := repo.FindBackInStockSubscription(ctx, withStore.ID)
	if err != nil || got == nil || got.StoreID != storeID || got.Language != "pl" {
		t.Fatalf("find = %+v, %v", got, err)
	}
	dup := withStore
	dup.ID = id.New()
	if existing, err := repo.CreateBackInStockSubscription(ctx, dup); err != nil || existing == nil || existing.StoreID != storeID {
		t.Fatalf("open duplicate = %+v, %v", existing, err)
	}

	mustExec(t, db, "DELETE FROM stores WHERE id = $1", storeID)
	seedStock(t, stockRepo, vid, 2)
	claimed, err := repo.ClaimBackInStockReady(ctx, pid, 10, now)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	for _, s := range claimed {
		if s.StoreID != "" {
			t.Fatalf("deleted store: StoreID = %q, want empty", s.StoreID)
		}
		if s.ID == withStore.ID && s.Language != "pl" {
			t.Fatalf("language = %q, want pl", s.Language)
		}
		if s.ID == plain.ID && s.Language != "" {
			t.Fatalf("plain language = %q, want empty", s.Language)
		}
	}
}
