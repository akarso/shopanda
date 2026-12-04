package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1903: status-only compare-and-set used to close the cart at checkout.

func newCheckoutStatusFixture(t *testing.T) (*postgres.CartRepo, cart.Cart) {
	t.Helper()
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})
	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	c := mustNewCart(t, "EUR")
	if err := c.AddItem(id.New(), 2, shared.MustNewMoney(1500, "EUR")); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	if err := repo.Save(context.Background(), &c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return repo, c
}

func TestCartRepo_CloseForCheckout_ClosesAndKeepsItems(t *testing.T) {
	repo, c := newCheckoutStatusFixture(t)
	ctx := context.Background()

	v, err := repo.CloseForCheckout(ctx, c.ID, c.Version)
	if err != nil {
		t.Fatalf("CloseForCheckout: %v", err)
	}
	if v != c.Version+1 {
		t.Fatalf("version = %d, want %d", v, c.Version+1)
	}
	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Status() != cart.CartStatusCheckedOut || got.Version != v {
		t.Fatalf("stored status=%q version=%d, want checked_out/%d", got.Status(), got.Version, v)
	}
	if len(got.Items) != 1 || got.Items[0].Quantity != 2 {
		t.Fatalf("items = %+v, want the original line", got.Items)
	}
	// A stale full Save (old version) must not reopen the cart.
	if err := repo.Save(ctx, &c); err == nil {
		t.Fatal("Save with the pre-close version succeeded")
	}
}

func TestCartRepo_CloseForCheckout_VersionMismatch(t *testing.T) {
	repo, c := newCheckoutStatusFixture(t)
	_, err := repo.CloseForCheckout(context.Background(), c.ID, c.Version+5)
	if !errors.Is(err, cart.ErrCheckoutStatusConflict) {
		t.Fatalf("err = %v, want ErrCheckoutStatusConflict", err)
	}
	got, _ := repo.FindByID(context.Background(), c.ID)
	if !got.IsActive() || got.Version != c.Version {
		t.Fatalf("cart changed: status=%q version=%d", got.Status(), got.Version)
	}
}

func TestCartRepo_CloseForCheckout_WrongStatus(t *testing.T) {
	repo, c := newCheckoutStatusFixture(t)
	ctx := context.Background()
	v, err := repo.CloseForCheckout(ctx, c.ID, c.Version)
	if err != nil {
		t.Fatalf("first close: %v", err)
	}
	// Same (current) version but already checked_out.
	if _, err := repo.CloseForCheckout(ctx, c.ID, v); !errors.Is(err, cart.ErrCheckoutStatusConflict) {
		t.Fatalf("second close err = %v, want ErrCheckoutStatusConflict", err)
	}
	// Reopen requires checked_out: an active cart is a conflict.
	v2, err := repo.ReopenAfterCheckout(ctx, c.ID, v)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, err := repo.ReopenAfterCheckout(ctx, c.ID, v2); !errors.Is(err, cart.ErrCheckoutStatusConflict) {
		t.Fatalf("reopen of active cart err = %v, want ErrCheckoutStatusConflict", err)
	}
}

func TestCartRepo_CloseForCheckout_MissingCart(t *testing.T) {
	repo, _ := newCheckoutStatusFixture(t)
	if _, err := repo.CloseForCheckout(context.Background(), id.New(), 1); !errors.Is(err, cart.ErrCheckoutStatusConflict) {
		t.Fatalf("err = %v, want ErrCheckoutStatusConflict", err)
	}
	if _, err := repo.CloseForCheckout(context.Background(), "", 1); err == nil || errors.Is(err, cart.ErrCheckoutStatusConflict) {
		t.Fatalf("empty id err = %v, want a plain error", err)
	}
}

func TestCartRepo_ReopenAfterCheckout(t *testing.T) {
	repo, c := newCheckoutStatusFixture(t)
	ctx := context.Background()
	v, err := repo.CloseForCheckout(ctx, c.ID, c.Version)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := repo.ReopenAfterCheckout(ctx, c.ID, v-1); !errors.Is(err, cart.ErrCheckoutStatusConflict) {
		t.Fatalf("reopen with stale version err = %v, want ErrCheckoutStatusConflict", err)
	}
	v2, err := repo.ReopenAfterCheckout(ctx, c.ID, v)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, _ := repo.FindByID(ctx, c.ID)
	if !got.IsActive() || got.Version != v2 || v2 != v+1 {
		t.Fatalf("stored status=%q version=%d, want active/%d", got.Status(), got.Version, v+1)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(got.Items))
	}
}

func TestCartRepo_CloseForCheckout_ParallelOneWins(t *testing.T) {
	repo, c := newCheckoutStatusFixture(t)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = repo.CloseForCheckout(context.Background(), c.ID, c.Version)
		}(i)
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, cart.ErrCheckoutStatusConflict):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("wins = %d, want 1", wins)
	}
}
