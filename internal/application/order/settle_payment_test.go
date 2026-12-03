package order_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	orderapp "github.com/akarso/shopanda/internal/application/order"
	domainOrder "github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// settleRepo is a stateful in-memory order store with a compare-and-set
// status write, matching the postgres UpdateStatusIf / FailIfPending SQL.
type settleRepo struct {
	mu        sync.Mutex
	rows      map[string]domainOrder.Order
	beforeCAS func() // runs once before the first UpdateStatusIf
	findErr   error
	casCalls  int
}

func newSettleRepo(t *testing.T, status domainOrder.OrderStatus) (*settleRepo, string) {
	t.Helper()
	item, err := domainOrder.NewItem("v-1", "SKU-1", "Shirt", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := domainOrder.NewOrder("ord-1", "cust-1", "", "EUR", []domainOrder.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetStatusFromDB(string(status)); err != nil {
		t.Fatalf("SetStatusFromDB: %v", err)
	}
	return &settleRepo{rows: map[string]domainOrder.Order{o.ID: o}}, o.ID
}

func (r *settleRepo) FindByID(_ context.Context, id string) (*domainOrder.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.findErr != nil {
		return nil, r.findErr
	}
	o, ok := r.rows[id]
	if !ok {
		return nil, nil
	}
	return &o, nil
}

func (r *settleRepo) UpdateStatusIf(_ context.Context, o *domainOrder.Order, expected domainOrder.OrderStatus) (bool, error) {
	if hook := r.beforeCAS; hook != nil {
		r.beforeCAS = nil
		hook()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.casCalls++
	row, ok := r.rows[o.ID]
	if !ok || row.Status() != expected {
		return false, nil
	}
	r.rows[o.ID] = *o
	return true, nil
}

func (r *settleRepo) FailIfPending(_ context.Context, id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.rows[id]
	if !ok || row.Status() != domainOrder.OrderStatusPending {
		return false, nil
	}
	if err := row.Fail(); err != nil {
		return false, err
	}
	r.rows[id] = row
	return true, nil
}

func (r *settleRepo) status(id string) domainOrder.OrderStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := r.rows[id]
	return row.Status()
}

type paidRecorder struct {
	mu     sync.Mutex
	events []domainOrder.OrderStatusChangedData
}

func (p *paidRecorder) handler(_ context.Context, evt event.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, evt.Data.(domainOrder.OrderStatusChangedData))
	return nil
}

func newSettler(t *testing.T, repo *settleRepo) (*orderapp.PaymentSettler, *paidRecorder, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	log := logger.NewWithWriter(&logs, "debug")
	bus := event.NewBus(log)
	rec := &paidRecorder{}
	bus.On(domainOrder.EventOrderPaid, rec.handler)
	return orderapp.NewPaymentSettler(repo, repo, bus, log), rec, &logs
}

func TestPaymentSettler_PendingToPaidPublishesOldStatus(t *testing.T) {
	for _, from := range []domainOrder.OrderStatus{domainOrder.OrderStatusPending, domainOrder.OrderStatusConfirmed} {
		t.Run(string(from), func(t *testing.T) {
			repo, id := newSettleRepo(t, from)
			s, rec, _ := newSettler(t, repo)
			o, err := s.Settle(context.Background(), "test", id, "pay-1")
			if err != nil {
				t.Fatalf("Settle: %v", err)
			}
			if o == nil || o.Status() != domainOrder.OrderStatusPaid {
				t.Fatalf("returned order = %+v, want paid", o)
			}
			if got := repo.status(id); got != domainOrder.OrderStatusPaid {
				t.Fatalf("stored status = %q, want paid", got)
			}
			if len(rec.events) != 1 {
				t.Fatalf("order.paid count = %d, want 1", len(rec.events))
			}
			if rec.events[0].OldStatus != string(from) || rec.events[0].NewStatus != string(domainOrder.OrderStatusPaid) {
				t.Fatalf("event = %+v, want %s → paid", rec.events[0], from)
			}
		})
	}
}

func TestPaymentSettler_AlreadyPaidRepublishes(t *testing.T) {
	repo, id := newSettleRepo(t, domainOrder.OrderStatusPaid)
	s, rec, _ := newSettler(t, repo)
	for i := 0; i < 2; i++ {
		if _, err := s.Settle(context.Background(), "test", id, "pay-1"); err != nil {
			t.Fatalf("Settle #%d: %v", i+1, err)
		}
	}
	if repo.casCalls != 0 {
		t.Fatalf("UpdateStatusIf calls = %d, want 0", repo.casCalls)
	}
	if len(rec.events) != 2 {
		t.Fatalf("order.paid count = %d, want 2 (one per call)", len(rec.events))
	}
	if rec.events[0].OldStatus != string(domainOrder.OrderStatusPaid) {
		t.Fatalf("OldStatus = %q, want paid", rec.events[0].OldStatus)
	}
}

func TestPaymentSettler_NotPayableNoTransitionNoEvent(t *testing.T) {
	for _, from := range []domainOrder.OrderStatus{domainOrder.OrderStatusFailed, domainOrder.OrderStatusCancelled} {
		t.Run(string(from), func(t *testing.T) {
			repo, id := newSettleRepo(t, from)
			s, rec, logs := newSettler(t, repo)
			if _, err := s.Settle(context.Background(), "test", id, "pay-9"); err != nil {
				t.Fatalf("Settle: %v", err)
			}
			if got := repo.status(id); got != from {
				t.Fatalf("stored status = %q, want %q", got, from)
			}
			if len(rec.events) != 0 {
				t.Fatalf("order.paid count = %d, want 0", len(rec.events))
			}
			out := logs.String()
			for _, want := range []string{`"level":"error"`, "order.settle_payment.order_not_payable", id, "pay-9"} {
				if !strings.Contains(out, want) {
					t.Fatalf("log missing %q: %s", want, out)
				}
			}
		})
	}
}

func TestPaymentSettler_CASLostToFailIfPendingKeepsFailed(t *testing.T) {
	repo, id := newSettleRepo(t, domainOrder.OrderStatusPending)
	s, rec, _ := newSettler(t, repo)
	repo.beforeCAS = func() {
		if changed, err := repo.FailIfPending(context.Background(), id); err != nil || !changed {
			t.Fatalf("FailIfPending = %v, %v", changed, err)
		}
	}
	if _, err := s.Settle(context.Background(), "test", id, "pay-1"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if got := repo.status(id); got != domainOrder.OrderStatusFailed {
		t.Fatalf("stored status = %q, want failed", got)
	}
	if len(rec.events) != 0 {
		t.Fatalf("order.paid count = %d, want 0", len(rec.events))
	}
}

func TestPaymentSettler_CASLostToConfirmRetriesOnce(t *testing.T) {
	repo, id := newSettleRepo(t, domainOrder.OrderStatusPending)
	s, rec, _ := newSettler(t, repo)
	repo.beforeCAS = func() {
		repo.mu.Lock()
		row := repo.rows[id]
		_ = row.Confirm()
		repo.rows[id] = row
		repo.mu.Unlock()
	}
	if _, err := s.Settle(context.Background(), "test", id, "pay-1"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if got := repo.status(id); got != domainOrder.OrderStatusPaid {
		t.Fatalf("stored status = %q, want paid", got)
	}
	if len(rec.events) != 1 || rec.events[0].OldStatus != string(domainOrder.OrderStatusConfirmed) {
		t.Fatalf("events = %+v, want one confirmed → paid", rec.events)
	}
}

func TestPaymentSettler_LoadErrorReturned(t *testing.T) {
	repo, id := newSettleRepo(t, domainOrder.OrderStatusPending)
	repo.findErr = errors.New("db down")
	s, rec, _ := newSettler(t, repo)
	if _, err := s.Settle(context.Background(), "test", id, ""); err == nil {
		t.Fatal("expected error")
	}
	if len(rec.events) != 0 {
		t.Fatalf("order.paid count = %d, want 0", len(rec.events))
	}
}

func TestPaymentSettler_PublishErrorLoggedNotReturned(t *testing.T) {
	repo, id := newSettleRepo(t, domainOrder.OrderStatusPending)
	var logs bytes.Buffer
	log := logger.NewWithWriter(&logs, "debug")
	bus := event.NewBus(log)
	bus.On(domainOrder.EventOrderPaid, func(context.Context, event.Event) error { return errors.New("handler down") })
	s := orderapp.NewPaymentSettler(repo, repo, bus, log)
	if _, err := s.Settle(context.Background(), "test", id, ""); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if got := repo.status(id); got != domainOrder.OrderStatusPaid {
		t.Fatalf("stored status = %q, want paid", got)
	}
	if !strings.Contains(logs.String(), "order.settle_payment.publish_failed") {
		t.Fatalf("publish failure not logged: %s", logs.String())
	}
}
