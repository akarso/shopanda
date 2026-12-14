package postgres_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/migrate"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

func TestPaymentRepo_ListExpiredPending(t *testing.T) {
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
	now := time.Now().UTC().Truncate(time.Microsecond)
	cutoff := now.Add(-24 * time.Hour)

	add := func(method string, age time.Duration, status payment.PaymentStatus, orderStatus string) string {
		t.Helper()
		orderID := mustInsertOrder(t, db)
		if orderStatus != "pending" {
			mustExec(t, db, `UPDATE orders SET status = $1 WHERE id = $2`, orderStatus, orderID)
		}
		p, err := payment.NewPayment(id.New(), orderID, payment.PaymentMethod(method), shared.MustNewMoney(500, "EUR"))
		if err != nil {
			t.Fatalf("NewPayment: %v", err)
		}
		switch status {
		case payment.StatusFailed:
			if err := p.Fail(); err != nil {
				t.Fatal(err)
			}
		case payment.StatusCompleted:
			if err := p.Complete("ref"); err != nil {
				t.Fatal(err)
			}
		}
		p.CreatedAt = now.Add(-age)
		p.UpdatedAt = p.CreatedAt
		if err := repo.Create(ctx, &p); err != nil {
			t.Fatalf("Create: %v", err)
		}
		return p.ID
	}

	oldest := add("payu", 30*time.Hour, payment.StatusPending, "pending")
	stuckFailed := add("payu", 26*time.Hour, payment.StatusFailed, "pending")
	old := add("blik", 25*time.Hour, payment.StatusPending, "pending")
	add("payu", 23*time.Hour, payment.StatusPending, "pending")   // inside the window
	add("manual", 30*time.Hour, payment.StatusPending, "pending") // not a listed method
	add("payu", 30*time.Hour, payment.StatusCompleted, "paid")
	add("payu", 30*time.Hour, payment.StatusPending, "paid")      // order paid another way
	add("payu", 30*time.Hour, payment.StatusPending, "cancelled") // order no longer waits
	add("payu", 30*time.Hour, payment.StatusFailed, "failed")     // compensation done

	got, err := repo.ListExpiredPending(ctx, []string{"payu", "blik"}, cutoff, 10)
	if err != nil {
		t.Fatalf("ListExpiredPending: %v", err)
	}
	var ids []string
	for _, p := range got {
		ids = append(ids, p.ID)
	}
	want := []string{oldest, stuckFailed, old}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v (oldest first)", ids, want)
		}
	}

	limited, err := repo.ListExpiredPending(ctx, []string{"payu", "blik"}, cutoff, 1)
	if err != nil || len(limited) != 1 || limited[0].ID != oldest {
		t.Fatalf("limit 1: %v, %v", limited, err)
	}
	none, err := repo.ListExpiredPending(ctx, nil, cutoff, 10)
	if err != nil || len(none) != 0 {
		t.Fatalf("no methods: %v, %v", none, err)
	}
}

// The sweep end to end: a plugin payment pending past the window fails, and
// payment.failed fails its order. A core method payment is left alone.
func TestPendingExpiry_Postgres_FailsPaymentAndOrder(t *testing.T) {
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
	stale := func(method string) (string, string) {
		t.Helper()
		orderID := mustInsertOrder(t, db)
		cleanupPaymentOrders(t, db, orderID)
		p := mustNewPayment(t, orderID)
		p.Method = payment.PaymentMethod(method)
		p.CreatedAt = time.Now().Add(-25 * time.Hour)
		p.UpdatedAt = p.CreatedAt
		if err := repo.Create(ctx, &p); err != nil {
			t.Fatalf("create payment: %v", err)
		}
		return p.ID, orderID
	}
	pluginPay, pluginOrder := stale("pgtest_expiry")
	manualPay, manualOrder := stale("manual")

	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	checkout.RegisterPaymentFailedCompensation(bus, orderRepo, nil, nil, log)
	app := &plugin.App{}
	if err := pluginsdk.AsHostFor(app, "acme").RegisterPaymentMethod("pgtest_expiry", extapi.MethodSchema{},
		func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
			return extapi.PaymentResult{}, nil
		}); err != nil {
		t.Fatal(err)
	}
	settle := paymentsettle.New(repo, bus).WithPaymentSettler(orderapp.NewPaymentSettler(orderRepo, orderRepo, bus, log))
	expiry := paymentsettle.NewPendingExpiry(repo, settle, app.PluginPaymentMethods, log)

	n, err := expiry.RunOnce(ctx)
	if err != nil || n != 1 {
		t.Fatalf("RunOnce: n=%d err=%v", n, err)
	}
	statuses := func(paymentID, orderID string) string {
		t.Helper()
		var ps, os string
		if err := db.QueryRow(`SELECT p.status, o.status FROM payments p JOIN orders o ON o.id = p.order_id WHERE p.id = $1 AND o.id = $2`, paymentID, orderID).Scan(&ps, &os); err != nil {
			t.Fatal(err)
		}
		return ps + "/" + os
	}
	if got := statuses(pluginPay, pluginOrder); got != "failed/failed" {
		t.Fatalf("plugin payment/order = %s, want failed/failed", got)
	}
	if got := statuses(manualPay, manualOrder); got != "pending/pending" {
		t.Fatalf("manual payment/order = %s, want pending/pending", got)
	}
	if n, err := expiry.RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("second run: n=%d err=%v", n, err)
	}
}
