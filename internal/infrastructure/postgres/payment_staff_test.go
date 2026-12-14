package postgres_test

import (
	"context"
	"io"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// Staff settle on the real tables: mark paid pays the order, mark failed fails
// it through the payment.failed compensation. The method is one no plugin
// registers (a removed plugin).
func TestStaffSettle_Postgres(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo, err := postgres.NewPaymentRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	orderRepo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	checkout.RegisterPaymentFailedCompensation(bus, orderRepo, nil, nil, log)
	settle := paymentsettle.New(repo, bus).WithPaymentSettler(orderapp.NewPaymentSettler(orderRepo, orderRepo, bus, log))
	staff := paymentsettle.NewStaff(repo, orderRepo, settle)

	pending := func() (string, string) {
		t.Helper()
		orderID := mustInsertOrder(t, db)
		cleanupPaymentOrders(t, db, orderID)
		p := mustNewPayment(t, orderID)
		p.Method = payment.PaymentMethod("removed_plugin_method")
		if err := repo.Create(ctx, &p); err != nil {
			t.Fatalf("create payment: %v", err)
		}
		return p.ID, orderID
	}
	statuses := func(paymentID string) string {
		t.Helper()
		var ps, os, ref string
		if err := db.QueryRow(`SELECT p.status, o.status, COALESCE(p.provider_ref, '') FROM payments p JOIN orders o ON o.id = p.order_id WHERE p.id = $1`, paymentID).Scan(&ps, &os, &ref); err != nil {
			t.Fatal(err)
		}
		return ps + "/" + os + "/" + ref
	}

	paid, _ := pending()
	if _, err := staff.MarkPaid(ctx, paid, "BANK-42"); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	if got := statuses(paid); got != "completed/paid/BANK-42" {
		t.Fatalf("after mark paid: %s", got)
	}
	if _, err := staff.MarkPaid(ctx, paid, "BANK-42"); err == nil {
		t.Fatal("a completed payment cannot be marked paid again")
	}

	failed, _ := pending()
	if _, err := staff.MarkFailed(ctx, failed); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	if got := statuses(failed); got != "failed/failed/" {
		t.Fatalf("after mark failed: %s", got)
	}
}
