package paymentsettle_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type expiredLister struct {
	batches [][]*payment.Payment
	calls   int
	methods []string
	before  time.Time
	limit   int
}

func (l *expiredLister) ListExpiredPending(_ context.Context, methods []string, before time.Time, limit int) ([]*payment.Payment, error) {
	l.methods, l.before, l.limit = methods, before, limit
	if l.calls >= len(l.batches) {
		l.calls++
		return nil, nil
	}
	b := l.batches[l.calls]
	l.calls++
	return b, nil
}

type pickyRepo struct {
	payment.PaymentRepository
	errs    map[string]error
	updated []string
}

func (r *pickyRepo) UpdateStatus(_ context.Context, p *payment.Payment, _ time.Time) error {
	if err := r.errs[p.ID]; err != nil {
		return err
	}
	r.updated = append(r.updated, p.ID)
	return nil
}

func stalePayment(t *testing.T, id string, status payment.PaymentStatus) *payment.Payment {
	t.Helper()
	p, err := payment.NewPayment(id, "order-"+id, "example_invoice", shared.MustNewMoney(100, "PLN"))
	if err != nil {
		t.Fatal(err)
	}
	if status == payment.StatusFailed {
		if err := p.Fail(); err != nil {
			t.Fatal(err)
		}
	}
	return &p
}

func expirySetup(t *testing.T, repo *pickyRepo) (*event.Bus, *[]string) {
	t.Helper()
	bus := event.NewBus(logger.NewWithWriter(io.Discard, "error"))
	var failedOrders []string
	bus.On(payment.EventPaymentFailed, func(_ context.Context, e event.Event) error {
		failedOrders = append(failedOrders, e.Data.(payment.PaymentStatusChangedData).OrderID)
		return nil
	})
	return bus, &failedOrders
}

func TestPendingExpiry_FailsExpiredPluginPayments(t *testing.T) {
	repo := &pickyRepo{}
	bus, failedOrders := expirySetup(t, repo)
	pending := stalePayment(t, "p1", payment.StatusPending)
	stuck := stalePayment(t, "p2", payment.StatusFailed)
	lister := &expiredLister{batches: [][]*payment.Payment{{pending, stuck}}}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	expiry := paymentsettle.NewPendingExpiry(lister, paymentsettle.New(repo, bus),
		func() []string { return []string{"example_invoice"} }, logger.NewWithWriter(io.Discard, "error")).
		WithClock(func() time.Time { return now })
	n, err := expiry.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if n != 2 {
		t.Fatalf("expired = %d, want 2", n)
	}
	if pending.Status() != payment.StatusFailed || len(repo.updated) != 1 || repo.updated[0] != "p1" {
		t.Fatalf("pending payment: status %s, updated %v", pending.Status(), repo.updated)
	}
	if fmt.Sprint(*failedOrders) != "[order-p1 order-p2]" {
		t.Fatalf("payment.failed for %v, want both orders (the failed one republished)", *failedOrders)
	}
	if !lister.before.Equal(now.Add(-24*time.Hour)) || fmt.Sprint(lister.methods) != "[example_invoice]" {
		t.Fatalf("listed methods %v before %v", lister.methods, lister.before)
	}
}

func TestPendingExpiry_NoPluginMethodsListsNothing(t *testing.T) {
	repo := &pickyRepo{}
	bus, _ := expirySetup(t, repo)
	lister := &expiredLister{}
	expiry := paymentsettle.NewPendingExpiry(lister, paymentsettle.New(repo, bus),
		func() []string { return nil }, logger.NewWithWriter(io.Discard, "error"))
	n, err := expiry.RunOnce(context.Background())
	if err != nil || n != 0 || lister.calls != 0 {
		t.Fatalf("n=%d err=%v calls=%d", n, err, lister.calls)
	}
}

func TestPendingExpiry_ProviderWinsTheRace(t *testing.T) {
	repo := &pickyRepo{errs: map[string]error{"p1": apperror.Conflict("payment was modified concurrently")}}
	bus, failedOrders := expirySetup(t, repo)
	lister := &expiredLister{batches: [][]*payment.Payment{{
		stalePayment(t, "p1", payment.StatusPending),
		stalePayment(t, "p2", payment.StatusPending),
	}}}
	expiry := paymentsettle.NewPendingExpiry(lister, paymentsettle.New(repo, bus),
		func() []string { return []string{"example_invoice"} }, logger.NewWithWriter(io.Discard, "error"))
	n, err := expiry.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("a payment settled meanwhile is not an error: %v", err)
	}
	if n != 1 || fmt.Sprint(*failedOrders) != "[order-p2]" {
		t.Fatalf("n=%d failed=%v, want only p2", n, *failedOrders)
	}
}

func TestPendingExpiry_ErrorIsReportedAndOthersStillRun(t *testing.T) {
	boom := errors.New("db down")
	repo := &pickyRepo{errs: map[string]error{"p1": boom}}
	bus, failedOrders := expirySetup(t, repo)
	full := make([]*payment.Payment, 0, paymentsettle.PendingExpiryBatch)
	full = append(full, stalePayment(t, "p1", payment.StatusPending))
	for i := 1; i < paymentsettle.PendingExpiryBatch; i++ {
		full = append(full, stalePayment(t, fmt.Sprintf("q%d", i), payment.StatusPending))
	}
	lister := &expiredLister{batches: [][]*payment.Payment{full, {stalePayment(t, "never", payment.StatusPending)}}}
	expiry := paymentsettle.NewPendingExpiry(lister, paymentsettle.New(repo, bus),
		func() []string { return []string{"example_invoice"} }, logger.NewWithWriter(io.Discard, "error"))
	n, err := expiry.RunOnce(context.Background())
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if n != paymentsettle.PendingExpiryBatch-1 || len(*failedOrders) != paymentsettle.PendingExpiryBatch-1 {
		t.Fatalf("n=%d failed=%d, want the rest of the batch", n, len(*failedOrders))
	}
	if lister.calls != 1 {
		t.Fatalf("lister calls = %d: a batch with an error must not loop (it would list the same payment again)", lister.calls)
	}
}

func TestPendingExpiry_FullBatchesLoop(t *testing.T) {
	repo := &pickyRepo{}
	bus, failedOrders := expirySetup(t, repo)
	full := make([]*payment.Payment, 0, paymentsettle.PendingExpiryBatch)
	for i := 0; i < paymentsettle.PendingExpiryBatch; i++ {
		full = append(full, stalePayment(t, fmt.Sprintf("a%d", i), payment.StatusPending))
	}
	lister := &expiredLister{batches: [][]*payment.Payment{full, {stalePayment(t, "b0", payment.StatusPending)}}}
	expiry := paymentsettle.NewPendingExpiry(lister, paymentsettle.New(repo, bus),
		func() []string { return []string{"example_invoice"} }, logger.NewWithWriter(io.Discard, "error"))
	n, err := expiry.RunOnce(context.Background())
	if err != nil || n != paymentsettle.PendingExpiryBatch+1 || len(*failedOrders) != n {
		t.Fatalf("n=%d err=%v failed=%d", n, err, len(*failedOrders))
	}
	if lister.limit != paymentsettle.PendingExpiryBatch || lister.calls != 2 {
		t.Fatalf("limit=%d calls=%d", lister.limit, lister.calls)
	}
}
