package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/jackc/pgx/v5/pgconn"
)

// PR-1928 (F37): every payment method the domain accepts must be storable.
// Migration 012 allowed only 'manual', so a Stripe payment row was rejected.
func TestPaymentRepo_StoresBuiltInMethods(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM payments")
		db.Exec("DELETE FROM orders")
	})
	repo, err := postgres.NewPaymentRepo(db)
	if err != nil {
		t.Fatalf("NewPaymentRepo: %v", err)
	}
	ctx := context.Background()

	for _, m := range []payment.PaymentMethod{payment.MethodManual, payment.MethodStripe} {
		if !m.IsValid() {
			t.Fatalf("%q is not a valid domain method", m)
		}
		p, err := payment.NewPayment(id.New(), mustInsertOrder(t, db), m, shared.MustNewMoney(2500, "EUR"))
		if err != nil {
			t.Fatalf("NewPayment(%s): %v", m, err)
		}
		if err := repo.Create(ctx, &p); err != nil {
			t.Fatalf("Create(%s): %v", m, err)
		}
		got, err := repo.FindByID(ctx, p.ID)
		if err != nil || got == nil {
			t.Fatalf("FindByID(%s): %v, %v", m, got, err)
		}
		if got.Method != m {
			t.Fatalf("Method = %q, want %q", got.Method, m)
		}
	}
}

// Malformed codes are refused even when writing directly to PostgreSQL.
func TestPaymentRepo_RefusesMalformedMethod(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM payments")
		db.Exec("DELETE FROM orders")
	})
	_, err := db.Exec(`INSERT INTO payments (id, order_id, method, status, amount, currency)
		VALUES ($1, $2, 'Bad-Code', 'pending', 100, 'EUR')`, id.New(), mustInsertOrder(t, db))
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "payments_method_check" {
		t.Fatalf("expected method CHECK violation, got %v", err)
	}
}

// The original shipment constraint allowed only flat_rate.
func TestShippingRepo_StoresBuiltInMethods(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM shipments") })
	repo, err := postgres.NewShippingRepo(db)
	if err != nil {
		t.Fatalf("NewShippingRepo: %v", err)
	}
	ctx := context.Background()

	for _, m := range []shipping.ShippingMethod{shipping.MethodFlatRate, shipping.MethodWeightBased, shipping.MethodFreeShipping} {
		s, err := shipping.NewShipment(id.New(), "order-"+string(m), m, shared.MustNewMoney(500, "EUR"))
		if err != nil {
			t.Fatalf("NewShipment(%s): %v", m, err)
		}
		if err := repo.Create(ctx, &s); err != nil {
			t.Fatalf("Create(%s): %v", m, err)
		}
		got, err := repo.FindByID(ctx, s.ID)
		if err != nil || got == nil {
			t.Fatalf("FindByID(%s): %v, %v", m, got, err)
		}
		if got.Method != m {
			t.Fatalf("Method = %q, want %q", got.Method, m)
		}
	}
}
