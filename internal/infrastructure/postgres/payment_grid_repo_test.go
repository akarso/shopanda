package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918d3: order, provider ref and method search, status, newest/oldest
// and amount sorts both ways with stable ties.
func TestPaymentRepo_Grid(t *testing.T) {
	db := testDB(t)
	repo, err := postgres.NewPaymentRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	m := "g_" + tag + "_" // every method of this test starts so: the default filter
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(pid, method, status string, amount int64, ref string, created time.Time) string {
		t.Helper()
		orderID := mustInsertOrder(t, db)
		t.Cleanup(func() { db.Exec(`DELETE FROM orders WHERE id = $1`, orderID) })
		var refArg interface{}
		if ref != "" {
			refArg = ref
		}
		if _, err := db.Exec(`INSERT INTO payments (id, order_id, method, status, amount, currency, provider_ref, created_at) VALUES ($1, $2, $3, $4, $5, 'EUR', $6, $7)`,
			pid, orderID, m+method, status, amount, refArg, created); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec(`DELETE FROM payments WHERE id = $1`, pid) })
		return pid
	}
	// a and d share an amount; a is older but gets the larger id, so only
	// the created_at tie-break orders them a before d.
	idA, idD := id.New(), id.New()
	if idA < idD {
		idA, idD = idD, idA
	}
	a := add(idA, "stripe", "completed", 1500, "pi_"+tag+"_1", base)
	b := add(id.New(), "manual", "pending", 900, "", base.Add(time.Hour))
	c := add(id.New(), "acme", "refunded", 2000, "acme-"+tag+"-2", base.Add(2*time.Hour))
	d := add(idD, "stripe", "failed", 1500, "pi_"+tag+"_3", base.Add(2*time.Hour))
	lo, hi := c, d // same created_at: the tie breaks by id
	if hi < lo {
		lo, hi = hi, lo
	}
	var orderB string
	if err := db.QueryRow(`SELECT order_id::text FROM payments WHERE id = $1`, b).Scan(&orderB); err != nil {
		t.Fatal(err)
	}

	list := func(f payment.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Method == "" {
			f.Method = m
		}
		rows, err := repo.ListPaymentGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListPaymentGrid(%+v): %v", f, err)
		}
		n, err := repo.CountPaymentGrid(ctx, f)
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

	eq("created asc", list(payment.GridFilter{}), a, b, lo, hi)
	eq("created desc", list(payment.GridFilter{Desc: true}), hi, lo, b, a)
	eq("amount asc", list(payment.GridFilter{Sort: payment.SortAmount}), b, a, d, c)
	eq("amount desc", list(payment.GridFilter{Sort: payment.SortAmount, Desc: true}), c, d, a, b)
	eq("page", list(payment.GridFilter{Offset: 1, Limit: 2}), b, lo)
	eq("order id part", list(payment.GridFilter{Order: orderB[9:18]}), b)
	eq("order id upper case", list(payment.GridFilter{Order: strings.ToUpper(orderB[:8])}), b)
	eq("order % literal", list(payment.GridFilter{Order: "%"}))
	eq("provider ref", list(payment.GridFilter{ProviderRef: "PI_" + tag}), a, d)
	eq("provider ref trimmed", list(payment.GridFilter{ProviderRef: " pi_" + tag + " "}), a, d)
	eq("provider ref _ literal", list(payment.GridFilter{ProviderRef: "acme_" + tag}))
	eq("method", list(payment.GridFilter{Method: m + "STRIPE"}), a, d)
	eq("method part", list(payment.GridFilter{Method: tag + "_ac"}), c)
	eq("status", list(payment.GridFilter{Status: payment.StatusRefunded}), c)

	rows, err := repo.ListPaymentGrid(ctx, payment.GridFilter{Method: m, Limit: 10})
	if err != nil || len(rows) != 4 {
		t.Fatalf("rows: %v %v", rows, err)
	}
	if r := rows[0]; r.ID != a || r.Method != payment.PaymentMethod(m+"stripe") || r.Status() != payment.StatusCompleted || r.Amount.Amount() != 1500 || r.ProviderRef != "pi_"+tag+"_1" || !r.CreatedAt.Equal(base) {
		t.Fatalf("row = %+v", r)
	}
	if rows[1].ProviderRef != "" {
		t.Fatalf("no provider ref = %+v", rows[1])
	}
	for _, f := range []payment.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListPaymentGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListPaymentGrid(ctx, payment.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}
}
