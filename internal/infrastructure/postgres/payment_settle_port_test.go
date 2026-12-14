package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"sync"
	"testing"

	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/migrate"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

// The plugin payments port against the real payments table: the optimistic lock
// (updated_at with Postgres timestamp precision) must give a retry of the same ref
// success and exactly one winner for different refs.
func portOnPostgres(t *testing.T, method string) (pluginsdk.PaymentsPort, *postgres.PaymentRepo, string) {
	t.Helper()
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo, err := postgres.NewPaymentRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	orderID := mustInsertOrder(t, db)
	cleanupPaymentOrders(t, db, orderID)
	pay := mustNewPayment(t, orderID)
	pay.Method = payment.PaymentMethod(method)
	if err := repo.Create(context.Background(), &pay); err != nil {
		t.Fatalf("create payment: %v", err)
	}
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	orderRepo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	app := &plugin.App{}
	if err := app.BindPaymentsPort(pluginsdk.NewPaymentsBackend(paymentsettle.New(repo, bus).WithPaymentSettler(orderapp.NewPaymentSettler(orderRepo, orderRepo, bus, log)), log)); err != nil {
		t.Fatal(err)
	}
	h := pluginsdk.AsHostFor(app, "acme")
	if err := h.RegisterPaymentMethod(method, extapi.MethodSchema{}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RecordNeedsFor("acme", plugin.CapPayments)
	port, ok := h.Payments()
	if !ok {
		t.Fatal("no payments port")
	}
	return port, repo, pay.ID
}

func TestPaymentsPort_Postgres_ConcurrentSameRef(t *testing.T) {
	port, repo, id := portOnPostgres(t, "pgtest_same")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = port.MarkPaid(context.Background(), id, "same", 2500, "EUR")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	got, _ := repo.FindByID(context.Background(), id)
	if got.Status() != payment.StatusCompleted || got.ProviderRef != "same" {
		t.Fatalf("payment = %+v", got)
	}
}

func TestPaymentsPort_Postgres_ConcurrentDifferentRefs(t *testing.T) {
	port, repo, id := portOnPostgres(t, "pgtest_diff")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = port.MarkPaid(context.Background(), id, fmt.Sprintf("ref-%d", i), 2500, "EUR")
		}(i)
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		if err == nil {
			wins++
		} else if !pluginsdk.IsConflict(err) {
			t.Fatalf("loser = %v", err)
		}
	}
	got, _ := repo.FindByID(context.Background(), id)
	if wins != 1 || got.Status() != payment.StatusCompleted {
		t.Fatalf("wins=%d payment=%+v", wins, got)
	}
}

func TestPaymentsPort_Postgres_ConcurrentMarkFailed(t *testing.T) {
	port, repo, id := portOnPostgres(t, "pgtest_fail")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = port.MarkFailed(context.Background(), id, "declined")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	got, _ := repo.FindByID(context.Background(), id)
	if got.Status() != payment.StatusFailed {
		t.Fatalf("payment = %+v", got)
	}
}

// The RUNBOOK query for payments that hold money must return a completed payment on
// a cancelled order and on a failed one, and not a completed one on a normal order.
// cleanupPaymentOrders deletes the order and its payments after the test, so
// later tests in the package can clear orders (payments_order_id_fkey, PR-1994).
func cleanupPaymentOrders(t *testing.T, db *sql.DB, orderID string) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM payments WHERE order_id = $1`, orderID); err != nil {
			t.Errorf("cleanup payments: %v", err)
		}
		if _, err := db.Exec(`DELETE FROM orders WHERE id = $1`, orderID); err != nil {
			t.Errorf("cleanup order: %v", err)
		}
	})
}

func TestPaymentsPort_Postgres_RunbookHeldMoneyQuery(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo, err := postgres.NewPaymentRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, status := range []string{"cancelled", "failed", "paid"} {
		orderID := mustInsertOrder(t, db)
		cleanupPaymentOrders(t, db, orderID)
		mustExec(t, db, `UPDATE orders SET status = $1 WHERE id = $2`, status, orderID)
		p := mustNewPayment(t, orderID)
		if err := repo.Create(context.Background(), &p); err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, `UPDATE payments SET status = 'completed', provider_ref = 'r' WHERE id = $1`, p.ID)
		ids[status] = p.ID
	}
	rows, err := db.Query(`SELECT p.id FROM payments p JOIN orders o ON o.id = p.order_id
WHERE p.status = 'completed' AND (
  o.status IN ('cancelled', 'failed'))
ORDER BY p.updated_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		got[id] = true
	}
	if !got[ids["cancelled"]] || !got[ids["failed"]] || got[ids["paid"]] {
		t.Fatalf("held-money query returned %v, ids %v", got, ids)
	}
}
