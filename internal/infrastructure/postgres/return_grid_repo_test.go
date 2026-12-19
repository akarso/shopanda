package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/order"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918d2: order and customer (contact or account email) search, status,
// newest or oldest first with stable ties, the email on rows, items loaded.
func TestReturnRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM order_return_items")
		db.Exec("DELETE FROM order_returns")
		db.Exec("DELETE FROM order_items")
		db.Exec("DELETE FROM orders")
	})
	orders, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := postgres.NewReturnRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	cust := id.New()
	if _, err := db.Exec(`INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, 'Ala', 'Nowak')`, cust, "acct-"+tag+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM customers WHERE id = $1`, cust) })
	newOrder := func(customerID, email string) string {
		t.Helper()
		item, err := order.NewItem("var-1", "SKU-1", "Mug", 1, shared.MustNewMoney(1000, "EUR"))
		if err != nil {
			t.Fatal(err)
		}
		o, err := order.NewOrder(id.New(), customerID, email, "EUR", []order.Item{item})
		if err != nil {
			t.Fatal(err)
		}
		if err := orders.Save(ctx, &o); err != nil {
			t.Fatal(err)
		}
		return o.ID
	}
	account := newOrder(cust, "contact-"+tag+"@shop.test")
	guest := newOrder("", "guest-"+tag+"@shop.test")
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(orderID, customerID, status string, created time.Time) string {
		t.Helper()
		item, err := domainReturns.NewItem("var-1", "SKU-1", "Mug", 1, shared.MustNewMoney(1000, "EUR"))
		if err != nil {
			t.Fatal(err)
		}
		ret, err := domainReturns.NewReturn(id.New(), orderID, customerID, "damaged", "EUR", []domainReturns.Item{item})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Save(ctx, &ret); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE order_returns SET status = $2, created_at = $3 WHERE id = $1`, ret.ID, status, created); err != nil {
			t.Fatal(err)
		}
		return ret.ID
	}
	a := add(account, cust, "requested", base)
	b := add(guest, "", "approved", base.Add(time.Hour))
	c := add(guest, "", "rejected", base.Add(time.Hour))
	lo, hi := b, c // same created_at: the tie breaks by id
	if hi < lo {
		lo, hi = hi, lo
	}

	list := func(f domainReturns.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Customer == "" {
			f.Customer = tag
		}
		rows, err := repo.ListReturnGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListReturnGrid(%+v): %v", f, err)
		}
		n, err := repo.CountReturnGrid(ctx, f)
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
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}

	eq("newest first", list(domainReturns.GridFilter{}), hi, lo, a)
	eq("oldest first", list(domainReturns.GridFilter{Oldest: true}), a, lo, hi)
	eq("page", list(domainReturns.GridFilter{Offset: 1, Limit: 1}), lo)
	eq("order id part", list(domainReturns.GridFilter{Order: guest[9:18]}), hi, lo)
	eq("order id upper case", list(domainReturns.GridFilter{Order: strings.ToUpper(account[:8])}), a)
	eq("order % literal", list(domainReturns.GridFilter{Order: "%"}))
	eq("contact email", list(domainReturns.GridFilter{Customer: "GUEST-" + tag}), hi, lo)
	eq("account email", list(domainReturns.GridFilter{Customer: "acct-" + tag}), a)
	eq("contact email of an account order", list(domainReturns.GridFilter{Customer: "contact-" + tag}), a)
	eq("customer _ literal", list(domainReturns.GridFilter{Customer: "acct_" + tag}))
	eq("status", list(domainReturns.GridFilter{Status: domainReturns.StatusApproved}), b)

	rows, err := repo.ListReturnGrid(ctx, domainReturns.GridFilter{Customer: tag, Oldest: true, Limit: 10})
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows: %v %v", rows, err)
	}
	if r := rows[0]; r.ID != a || r.CustomerEmail != "acct-"+tag+"@example.test" || r.OrderID != account || len(r.Items()) != 1 || r.Status() != domainReturns.StatusRequested {
		t.Fatalf("account row = %+v", r)
	}
	if r := rows[1]; r.CustomerEmail != "guest-"+tag+"@shop.test" || r.CustomerID != "" {
		t.Fatalf("guest row = %+v", r)
	}
	for _, f := range []domainReturns.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListReturnGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListReturnGrid(ctx, domainReturns.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}
}
