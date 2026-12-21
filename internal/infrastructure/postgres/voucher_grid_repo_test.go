package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918e3: code and email search, status, both sorts both ways with
// stable ties, and the buyer's email.
func TestVoucherRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewVoucherRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	orderRepo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	cust := id.New()
	mustExec(t, db, `INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, 'Ala', 'Nowak')`, cust, "acct-"+tag+"@example.test")
	t.Cleanup(func() { db.Exec(`DELETE FROM customers WHERE id = $1`, cust) })
	newOrder := func(customerID, email string) string {
		t.Helper()
		item, err := order.NewItem("var-1", "SKU-V", "Pass", 1, shared.MustNewMoney(1000, "EUR"))
		if err != nil {
			t.Fatal(err)
		}
		o, err := order.NewOrder(id.New(), customerID, email, "EUR", []order.Item{item})
		if err != nil {
			t.Fatal(err)
		}
		if err := orderRepo.Save(ctx, &o); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			db.Exec(`DELETE FROM vouchers WHERE order_id = $1`, o.ID)
			db.Exec(`DELETE FROM order_items WHERE order_id = $1`, o.ID)
			db.Exec(`DELETE FROM orders WHERE id = $1`, o.ID)
		})
		return o.ID
	}
	guestID := newOrder("", "guest-"+tag+"@example.test")
	accountID := newOrder(cust, "contact-"+tag+"@example.test")
	prodID := id.New()
	mustExec(t, db, `INSERT INTO products (id, name, slug) VALUES ($1, $2, $3)`, prodID, "Pass", "pass-"+prodID)
	t.Cleanup(func() { db.Exec(`DELETE FROM products WHERE id = $1`, prodID) })

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	codes := map[string]string{}
	seq := 0
	add := func(vid, orderID, customerID string, max, redeemed int, void bool, issued time.Time) string {
		t.Helper()
		code := voucher.NormalizeCode(mustNewCode(t))
		var voided *time.Time
		if void {
			voided = &issued
		}
		mustExec(t, db, `INSERT INTO vouchers (id, code, order_id, order_item_id, product_id, variant_id, customer_id, seq, max_redemptions, redeemed_count, voided_at, issued_at, created_at)
			VALUES ($1, $2, $3, $4, $5, 'var-1', $6, $7, $8, $9, $10, $11, $11)`,
			vid, code, orderID, voucher.OrderItemKey(orderID, "var-1"), prodID, customerID, seq, max, redeemed, voided, issued)
		seq++
		codes[vid] = code
		return vid
	}
	// v3 and v4 both have no redemptions left; v3 is older but has the
	// larger id, so only the issued_at tie-break puts it first.
	lo, hi := id.New(), id.New()
	if hi < lo {
		lo, hi = hi, lo
	}
	v1 := add(id.New(), guestID, "", 1, 0, false, base)                    // issued, 1 left
	v2 := add(id.New(), accountID, cust, 5, 2, false, base.Add(time.Hour)) // partial, 3 left
	v3 := add(hi, accountID, cust, 3, 3, false, base.Add(2*time.Hour))     // redeemed, 0 left
	v4 := add(lo, guestID, "", 4, 0, true, base.Add(3*time.Hour))          // void: 0 left, not 4
	v5 := add(id.New(), guestID, "", 2, 0, false, base.Add(3*time.Hour))   // issued, 2 left
	// Void codes that were used: void wins over redeemed and partial.
	v6 := add(id.New(), guestID, "", 2, 2, true, base.Add(4*time.Hour))
	v7 := add(id.New(), guestID, "", 3, 1, true, base.Add(5*time.Hour))
	order := func(x, y string) (string, string) {
		if y < x {
			return y, x
		}
		return x, y
	}
	t45Lo, t45Hi := order(v4, v5) // same issued_at

	list := func(f voucher.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Email == "" {
			f.Email = tag
		}
		rows, err := repo.ListVoucherGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListVoucherGrid(%+v): %v", f, err)
		}
		n, err := repo.CountVoucherGrid(ctx, f)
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

	eq("issued asc", list(voucher.GridFilter{}), v1, v2, v3, t45Lo, t45Hi, v6, v7)
	eq("issued desc", list(voucher.GridFilter{Desc: true}), v7, v6, t45Hi, t45Lo, v3, v2, v1)
	eq("balance asc: void is 0, ties by issued", list(voucher.GridFilter{Sort: voucher.SortBalance}), v3, v4, v6, v7, v1, v5, v2)
	eq("balance desc", list(voucher.GridFilter{Sort: voucher.SortBalance, Desc: true}), v2, v5, v1, v7, v6, v4, v3)
	eq("page", list(voucher.GridFilter{Offset: 1, Limit: 2}), v2, v3)
	eq("guest email, case ignored", list(voucher.GridFilter{Email: "GUEST-" + tag}), v1, t45Lo, t45Hi, v6, v7)
	eq("account email", list(voucher.GridFilter{Email: "acct-" + tag}), v2, v3)
	eq("contact email of an account order", list(voucher.GridFilter{Email: "contact-" + tag}), v2, v3)
	eq("email trimmed", list(voucher.GridFilter{Email: "  acct-" + tag + "  "}), v2, v3)
	eq("email _ literal", list(voucher.GridFilter{Email: "t_" + tag}))
	c2 := codes[v2]
	eq("full code with dashes, any case", list(voucher.GridFilter{Code: strings.ToLower(voucher.FormatCode(c2))}), v2)
	eq("code part", list(voucher.GridFilter{Code: " " + c2[3:9] + " "}), v2)
	eq("issued", list(voucher.GridFilter{Status: voucher.StatusIssued}), v1, v5)
	eq("partial", list(voucher.GridFilter{Status: voucher.StatusPartiallyRedeemed}), v2)
	eq("redeemed", list(voucher.GridFilter{Status: voucher.StatusRedeemed}), v3)
	eq("void", list(voucher.GridFilter{Status: voucher.StatusVoid}), v4, v6, v7)
	eq("code % literal", list(voucher.GridFilter{Code: "%"}))

	rows, err := repo.ListVoucherGrid(ctx, voucher.GridFilter{Code: c2, Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("row: %+v %v", rows, err)
	}
	r := rows[0]
	if r.Code != c2 || r.OrderID != accountID || r.CustomerID != cust || r.ProductID != prodID || r.MaxRedemptions != 5 || r.RedeemedCount != 2 ||
		r.VoidedAt != nil || !r.IssuedAt.Equal(base.Add(time.Hour)) || r.Email != "acct-"+tag+"@example.test" {
		t.Fatalf("row = %+v", r)
	}
	rows, err = repo.ListVoucherGrid(ctx, voucher.GridFilter{Code: codes[v4], Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].Email != "guest-"+tag+"@example.test" || rows[0].VoidedAt == nil || rows[0].Status() != voucher.StatusVoid {
		t.Fatalf("guest row = %+v %v", rows, err)
	}
	for _, f := range []voucher.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListVoucherGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListVoucherGrid(ctx, voucher.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}
}
