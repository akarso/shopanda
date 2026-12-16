package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918c2: email, customer and product (name or SKU) search as
// substrings with % taken literally, oldest / newest first with an id
// tie-break, a selection by id, a count, and the account's name.
func TestBackInStockRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	repo, err := postgres.NewBackInStockRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	tag := id.New()[:8]
	product := func(name, sku string) string {
		t.Helper()
		pid, vid := id.New(), id.New()
		if _, err := db.Exec(`INSERT INTO products (id, name, slug) VALUES ($1, $2, $3)`, pid, name+" "+tag, "bisg-"+pid); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO variants (id, product_id, sku) VALUES ($1, $2, $3)`, vid, pid, sku+"-"+tag); err != nil {
			t.Fatal(err)
		}
		return pid
	}
	boot, hat := product("Boot 100%", "BT"), product("Hat", "HT_9")
	cust := id.New()
	if _, err := db.Exec(`INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, 'Ala', 'Nowak')`, cust, "acct-"+tag+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM customers WHERE id = $1`, cust) })
	base := time.Now().UTC().Truncate(time.Second)
	add := func(product, email, customer string, minutes int) string {
		t.Helper()
		s := inventory.BackInStockSubscription{ID: id.New(), ProductID: product, Email: email + "-" + tag + "@shop.test", CustomerID: customer,
			Status: inventory.SubscriptionPending, ConsentText: "ok", CreatedAt: base.Add(time.Duration(minutes) * time.Minute)}
		if _, err := repo.CreateBackInStockSubscription(ctx, s); err != nil {
			t.Fatalf("create: %v", err)
		}
		return s.ID
	}
	a := add(boot, "ala", cust, 1)
	b := add(hat, "bob", "", 2)
	c := add(hat, "cy", "", 2)
	lo, hi := b, c // same created_at: the tie breaks by id
	if hi < lo {
		lo, hi = hi, lo
	}

	list := func(f inventory.BackInStockListFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Product == "" && f.ProductID == "" {
			f.Product = tag
		}
		rows, err := repo.ListBackInStock(ctx, f)
		if err != nil {
			t.Fatalf("List %+v: %v", f, err)
		}
		n, err := repo.CountBackInStock(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID)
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

	eq("newest first", list(inventory.BackInStockListFilter{}), hi, lo, a)
	eq("oldest first", list(inventory.BackInStockListFilter{Oldest: true}), a, lo, hi)
	eq("page", list(inventory.BackInStockListFilter{Offset: 1, Limit: 1}), lo)
	eq("email part", list(inventory.BackInStockListFilter{Email: "BOB-"}), b)
	eq("email domain", list(inventory.BackInStockListFilter{Email: tag + "@shop"}), hi, lo, a)
	eq("email % literal", list(inventory.BackInStockListFilter{Email: "a%a"}))
	eq("customer", list(inventory.BackInStockListFilter{Customer: "ala now"}), a)
	eq("customer none for guests", list(inventory.BackInStockListFilter{Customer: "bob"}))
	eq("product name", list(inventory.BackInStockListFilter{Product: "hat " + tag}), hi, lo)
	eq("product sku", list(inventory.BackInStockListFilter{Product: "bt-" + tag}), a)
	eq("product % literal", list(inventory.BackInStockListFilter{ProductID: boot, Product: "t 1%0"}))
	eq("sku _ literal", list(inventory.BackInStockListFilter{ProductID: hat, Product: "HT_9"}), hi, lo)
	eq("product sku _ literal", list(inventory.BackInStockListFilter{ProductID: hat, Product: "HTx9"}))
	eq("ids", list(inventory.BackInStockListFilter{IDs: []string{a, c, "nope"}}), c, a)
	eq("only bad ids", list(inventory.BackInStockListFilter{IDs: []string{"nope"}}))
	eq("bad product id", list(inventory.BackInStockListFilter{ProductID: "nope"}))

	rows, err := repo.ListBackInStock(ctx, inventory.BackInStockListFilter{IDs: []string{a, b}, Limit: 10})
	if err != nil || len(rows) != 2 || rows[1].ID != a || rows[1].CustomerName != "Ala Nowak" || rows[0].CustomerName != "" || rows[1].ProductName != "Boot 100% "+tag {
		t.Fatalf("rows = %+v %v", rows, err)
	}
}

// PR-1918c2: all or nothing; only open sign-ups are unsubscribed.
func TestBackInStockRepo_UnsubscribeBatch(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	repo, err := postgres.NewBackInStockRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	pid := id.New()
	if _, err := db.Exec(`INSERT INTO products (id, name, slug) VALUES ($1, 'Lamp', $2)`, pid, "bisu-"+pid); err != nil {
		t.Fatal(err)
	}
	tag := id.New()[:8]
	base := time.Now().UTC().Truncate(time.Second)
	add := func(email string) string {
		t.Helper()
		s := inventory.BackInStockSubscription{ID: id.New(), ProductID: pid, Email: email + "-" + tag + "@x.test", Status: inventory.SubscriptionPending, ConsentText: "ok", CreatedAt: base}
		if _, err := repo.CreateBackInStockSubscription(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	pending, confirmed, gone := add("p"), add("c"), add("u")
	if ok, err := repo.ConfirmBackInStockSubscription(ctx, confirmed, base); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := repo.UnsubscribeBackInStock(ctx, gone, base); err != nil || !ok {
		t.Fatal(ok, err)
	}
	missing := id.New()
	status := func(sid string) (string, *time.Time) {
		t.Helper()
		var s string
		var at *time.Time
		if err := db.QueryRow(`SELECT status, unsubscribed_at FROM back_in_stock_subscriptions WHERE id = $1`, sid).Scan(&s, &at); err != nil {
			t.Fatal(err)
		}
		return s, at
	}

	at := base.Add(time.Hour)
	err = repo.UnsubscribeBackInStockBatch(ctx, []string{pending, gone, missing}, at)
	var refused *inventory.BackInStockRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (inventory.BackInStockRowError{SignupID: gone, Message: "sign-up is unsubscribed; only pending or confirmed sign-ups can be unsubscribed"}) ||
		refused.Rows[1] != (inventory.BackInStockRowError{SignupID: missing, Message: "sign-up not found"}) {
		t.Fatalf("refusal = %v", err)
	}
	if s, _ := status(pending); s != "pending" {
		t.Fatalf("refused batch wrote: %s", s)
	}
	if err := repo.UnsubscribeBackInStockBatch(ctx, []string{pending, confirmed}, at); err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{pending, confirmed} {
		if s, u := status(sid); s != "unsubscribed" || u == nil || !u.Equal(at) {
			t.Fatalf("%s: %s %v", sid, s, u)
		}
	}
	if _, u := status(gone); u == nil || !u.Equal(base) {
		t.Fatalf("already unsubscribed one changed: %v", u)
	}
}
