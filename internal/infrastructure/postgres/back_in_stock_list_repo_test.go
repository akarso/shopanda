package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-2114: staff list sign-ups by status, address and product, newest first,
// with the product's name and slug.
func TestBackInStockRepo_List(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	repo, err := postgres.NewBackInStockRepo(db)
	if err != nil {
		t.Fatalf("NewBackInStockRepo: %v", err)
	}
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	tag := id.New()[:8]
	newProduct := func(name string) string {
		t.Helper()
		p := mustNewProduct(t, name+" "+tag, "bis-"+name+"-"+tag)
		if err := products.Create(productRepoAdminCtx(), &p); err != nil {
			t.Fatalf("product: %v", err)
		}
		return p.ID
	}
	boot, hat := newProduct("boot"), newProduct("hat")
	alice := "alice-" + tag + "@example.test"
	bob := "bob-" + tag + "@example.test"
	base := time.Now().UTC().Truncate(time.Second)
	add := func(product, email string, minutes int) string {
		t.Helper()
		s := inventory.BackInStockSubscription{ID: id.New(), ProductID: product, Email: email, Status: inventory.SubscriptionPending, ConsentText: "ok", CreatedAt: base.Add(time.Duration(minutes) * time.Minute)}
		if _, err := repo.CreateBackInStockSubscription(ctx, s); err != nil {
			t.Fatalf("create: %v", err)
		}
		return s.ID
	}
	aliceBoot := add(boot, alice, 1)
	aliceHat := add(hat, alice, 2)
	bobBoot := add(boot, bob, 3)
	if ok, err := repo.ConfirmBackInStockSubscription(ctx, aliceHat, base); err != nil || !ok {
		t.Fatalf("confirm: %v %v", ok, err)
	}
	if ok, err := repo.UnsubscribeBackInStock(ctx, bobBoot, base.Add(time.Hour)); err != nil || !ok {
		t.Fatalf("unsubscribe: %v %v", ok, err)
	}

	ids := func(f inventory.BackInStockListFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		rows, err := repo.ListBackInStock(ctx, f)
		if err != nil {
			t.Fatalf("List %+v: %v", f, err)
		}
		out := make([]string, len(rows))
		for i, r := range rows {
			out[i] = r.ID
		}
		return out
	}
	equal := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", name, got, want)
			}
		}
	}

	equal("alice, newest first", ids(inventory.BackInStockListFilter{Email: alice}), []string{aliceHat, aliceBoot})
	equal("boot", ids(inventory.BackInStockListFilter{ProductID: boot}), []string{bobBoot, aliceBoot})
	equal("boot, pending", ids(inventory.BackInStockListFilter{ProductID: boot, Status: inventory.SubscriptionPending}), []string{aliceBoot})
	equal("alice, page 2", ids(inventory.BackInStockListFilter{Email: alice, Offset: 1, Limit: 1}), []string{aliceBoot})
	equal("unknown product id", ids(inventory.BackInStockListFilter{ProductID: "not-a-uuid"}), []string{})

	rows, err := repo.ListBackInStock(ctx, inventory.BackInStockListFilter{ProductID: boot, Email: bob, Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("bob boot: %v %v", rows, err)
	}
	r := rows[0]
	if r.ProductName != "boot "+tag || r.ProductSlug != "bis-boot-"+tag || r.Status != inventory.SubscriptionUnsubscribed {
		t.Errorf("row = %+v", r)
	}
	if r.UnsubscribedAt == nil || !r.UnsubscribedAt.Equal(base.Add(time.Hour)) {
		t.Errorf("unsubscribed_at = %v, want %v", r.UnsubscribedAt, base.Add(time.Hour))
	}
	if !r.CreatedAt.Equal(base.Add(3 * time.Minute)) {
		t.Errorf("created_at = %v", r.CreatedAt)
	}
}
