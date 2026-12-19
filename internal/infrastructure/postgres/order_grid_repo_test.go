package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918d: order and customer (contact email, account email or name)
// search, status and payment status, every sort both ways with stable
// ties, the grand total, the customer and payment on rows, items loaded.
func TestOrderRepo_OrderGrid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM payments")
		db.Exec("DELETE FROM order_items")
		db.Exec("DELETE FROM orders")
	})
	repo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	cust := id.New()
	if _, err := db.Exec(`INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, 'Ala', 'Nowak_%')`, cust, "acct-"+tag+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM customers WHERE id = $1`, cust) })
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(oid, customerID, email string, unit int64, status string, created time.Time, shipping, tax, fee int64, payStatus string) string {
		t.Helper()
		item, err := order.NewItem("var-1", "SKU-1", "Mug", 1, shared.MustNewMoney(unit, "EUR"))
		if err != nil {
			t.Fatal(err)
		}
		o, err := order.NewOrder(oid, customerID, email, "EUR", []order.Item{item})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Save(ctx, &o); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE orders SET status = $2, created_at = $3, shipping_amount = $4, tax_amount = $5, fee_amount = $6 WHERE id = $1`, o.ID, status, created, shipping, tax, fee); err != nil {
			t.Fatal(err)
		}
		if payStatus != "" {
			if _, err := db.Exec(`INSERT INTO payments (id, order_id, method, status, amount, currency) VALUES ($1, $2, 'manual', $3, 100, 'EUR')`, id.New(), o.ID, payStatus); err != nil {
				t.Fatal(err)
			}
		}
		return o.ID
	}
	// a and d share a total and a status; a is older but gets the larger
	// id, so only the created_at tie-break orders them a before d.
	idA, idD := id.New(), id.New()
	if idA < idD {
		idA, idD = idD, idA
	}
	// Grand totals: a 1000+500 = 1500, b 1200+350 fee = 1550,
	// c 900+700 tax = 1600, d 1500.
	a := add(idA, cust, "", 1000, "paid", base, 500, 0, 0, "completed")
	b := add(id.New(), "", "guest-"+tag+"@shop.test", 1200, "pending", base.Add(time.Hour), 0, 0, 350, "pending")
	c := add(id.New(), "", "cy-"+tag+"@shop.test", 900, "cancelled", base.Add(2*time.Hour), 0, 700, 0, "")
	d := add(idD, cust, "contact-"+tag+"@shop.test", 1500, "paid", base.Add(2*time.Hour), 0, 0, 0, "refunded")
	lo, hi := c, d // same created_at: the tie breaks by id
	if hi < lo {
		lo, hi = hi, lo
	}

	list := func(f order.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Customer == "" {
			f.Customer = tag
		}
		rows, err := repo.ListOrderGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListOrderGrid(%+v): %v", f, err)
		}
		n, err := repo.CountOrderGrid(ctx, f)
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

	eq("created asc", list(order.GridFilter{}), a, b, lo, hi)
	eq("created desc", list(order.GridFilter{Desc: true}), hi, lo, b, a)
	eq("total asc", list(order.GridFilter{Sort: order.SortTotal}), a, d, b, c)
	eq("total desc", list(order.GridFilter{Sort: order.SortTotal, Desc: true}), c, b, d, a)
	eq("status asc", list(order.GridFilter{Sort: order.SortStatus}), c, a, d, b)
	eq("status desc", list(order.GridFilter{Sort: order.SortStatus, Desc: true}), b, d, a, c)
	eq("page", list(order.GridFilter{Offset: 1, Limit: 2}), b, lo)
	eq("order id part", list(order.GridFilter{Order: b[9:18]}), b)
	eq("order id upper case", list(order.GridFilter{Order: strings.ToUpper(b[:8])}), b)
	eq("order % literal", list(order.GridFilter{Order: "%"}))
	eq("order _ literal", list(order.GridFilter{Order: b[:7] + "_"}))
	eq("customer _ literal", list(order.GridFilter{Customer: "nowa_"}))
	eq("contact email", list(order.GridFilter{Customer: "GUEST-" + tag}), b)
	eq("account email", list(order.GridFilter{Customer: "acct-" + tag}), a, d)
	eq("status", list(order.GridFilter{Status: order.OrderStatusPaid}), a, d)
	eq("payment status", list(order.GridFilter{PaymentStatus: "refunded"}), d)
	eq("payment pending", list(order.GridFilter{PaymentStatus: "pending"}), b)

	rows, err := repo.ListOrderGrid(ctx, order.GridFilter{Customer: "ala nowak_%", Limit: 10})
	if err != nil || len(rows) != 2 {
		t.Fatalf("name search (with literal _ and %%): %v %v", rows, err)
	}
	if rows, _ := repo.ListOrderGrid(ctx, order.GridFilter{Customer: "ala nowakx", Limit: 10}); len(rows) != 0 {
		t.Fatalf("_ must be literal: %v", rows)
	}
	r := rows[0]
	if r.ID != a || r.CustomerName != "Ala Nowak_%" || r.CustomerEmail != "acct-"+tag+"@example.test" || r.PaymentStatus != "completed" || len(r.Items()) != 1 || r.Status() != order.OrderStatusPaid {
		t.Fatalf("row = %+v", r)
	}
	rows, _ = repo.ListOrderGrid(ctx, order.GridFilter{Customer: "cy-" + tag, Limit: 10})
	if len(rows) != 1 || rows[0].CustomerName != "" || rows[0].CustomerEmail != "" || rows[0].PaymentStatus != "" {
		t.Fatalf("guest without payment = %+v", rows)
	}
	for _, f := range []order.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListOrderGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListOrderGrid(ctx, order.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}
}
