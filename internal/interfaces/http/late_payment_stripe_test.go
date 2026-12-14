package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	shophttp "github.com/akarso/shopanda/internal/interfaces/http"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1920: payment_intent.succeeded for a failed Stripe payment goes to
// LatePayment (revive or refund) instead of already_processed. In-memory
// repositories with the Postgres guard rules; the Postgres behaviour is
// covered in late_payment_postgres_test.go.

// statefulPayments stores one payment with the optimistic updated_at lock.
type statefulPayments struct {
	mockPaymentRepo
	mu  sync.Mutex
	row payment.Payment
}

func (s *statefulPayments) FindByID(_ context.Context, id string) (*payment.Payment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.row.ID != id {
		return nil, nil
	}
	cp := s.row
	return &cp, nil
}

func (s *statefulPayments) UpdateStatus(_ context.Context, p *payment.Payment, prev time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.row.ID != p.ID || !s.row.UpdatedAt.Equal(prev) {
		return apperror.Conflict("payment was modified concurrently")
	}
	s.row = *p
	return nil
}

// fakeReviver applies the revive guards to the in-memory stores, or
// refuses with err.
type fakeReviver struct {
	payments *statefulPayments
	orders   *settleOrderStore
	err      error
	calls    int
}

func (r *fakeReviver) ReviveForLatePayment(_ context.Context, rv order.LatePaymentRevival) (order.LatePaymentRevivalResult, error) {
	r.calls++
	if r.err != nil {
		return order.LatePaymentRevivalResult{}, r.err
	}
	r.payments.mu.Lock()
	defer r.payments.mu.Unlock()
	if r.payments.row.Status() != payment.StatusFailed || r.orders.row.Status() != order.OrderStatusFailed {
		return order.LatePaymentRevivalResult{}, order.ErrLatePaymentResolved
	}
	p := r.payments.row
	if err := p.CompleteAfterFailure(rv.PaymentProviderRef); err != nil {
		return order.LatePaymentRevivalResult{}, err
	}
	r.payments.row = p
	r.orders.row = *rv.Order
	return order.LatePaymentRevivalResult{Reserved: 1}, nil
}

type stripeLateRefunder struct {
	refs    []string
	amounts []int64
}

func (*stripeLateRefunder) Method() payment.PaymentMethod { return payment.MethodStripe }

func (*stripeLateRefunder) Initiate(context.Context, *payment.Payment, map[string]any) (payment.ProviderResult, error) {
	return payment.ProviderResult{}, nil
}

func (r *stripeLateRefunder) Refund(_ context.Context, ref string, amount int64, _ string, _ string) (payment.RefundResult, error) {
	r.refs = append(r.refs, ref)
	r.amounts = append(r.amounts, amount)
	return payment.RefundResult{ProviderRef: "re_1"}, nil
}

type stripeLateSetup struct {
	mux      *http.ServeMux
	payments *statefulPayments
	orders   *settleOrderStore
	reviver  *fakeReviver
	refunder *stripeLateRefunder
	log      *lateLog
	paid     int
	refunded int
}

func newStripeLateSetup(t *testing.T, payStatus payment.PaymentStatus, orderStatus order.OrderStatus, withRefunder bool) *stripeLateSetup {
	t.Helper()
	py, err := payment.NewPayment("pay-stripe-1", "ord-1", payment.MethodStripe, shared.MustNewMoney(2500, "EUR"))
	if err != nil {
		t.Fatalf("NewPayment: %v", err)
	}
	py.ProviderRef = "pi_1"
	switch payStatus {
	case payment.StatusFailed:
		_ = py.Fail()
	case payment.StatusCompleted:
		_ = py.Complete("pi_1")
	}
	s := &stripeLateSetup{
		payments: &statefulPayments{row: py},
		orders:   newSettleOrderStore(t, orderStatus),
		refunder: &stripeLateRefunder{},
		log:      &lateLog{},
	}
	s.reviver = &fakeReviver{payments: s.payments, orders: s.orders}
	bus := event.NewBus(webhookTestLogger())
	bus.On(order.EventOrderPaid, func(context.Context, event.Event) error { s.paid++; return nil })
	bus.On(payment.EventPaymentRefunded, func(context.Context, event.Event) error { s.refunded++; return nil })
	settler := orderapp.NewPaymentSettler(s.orders, s.orders, bus, webhookTestLogger())
	var refunders checkout.RefunderLookup
	if withRefunder {
		registry := payment.NewProviderRegistry()
		if err := registry.Register(s.refunder, checkoutmethod.Schema{DefaultEnabled: false}); err != nil {
			t.Fatal(err)
		}
		registry.Freeze()
		if _, err := registry.Resolve("stripe"); err == nil {
			t.Fatal("disabled Stripe was offered to checkout")
		}
		refunders = registry.Refunder
	}
	late := checkout.NewLatePayment(s.payments, s.orders, s.reviver, settler, refunders, bus, s.log)
	h := shophttp.NewStripeWebhookHandler(s.payments, bus, testStripeWebhookSecret).
		WithPaymentSettler(settler).
		WithLatePayment(late)
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("POST /api/v1/payments/webhook/stripe", h.Handle())
	return s
}

func (s *stripeLateSetup) succeeded(t *testing.T) (int, string) {
	t.Helper()
	body := stripeEvent("payment_intent.succeeded", "pi_1", "pay-stripe-1")
	req := httptest.NewRequest("POST", "/api/v1/payments/webhook/stripe", strings.NewReader(string(body)))
	req.Header.Set("Stripe-Signature", stripeSignatureHeader(testStripeWebhookSecret, body))
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	var resp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec.Code, resp.Data.Status
}

func TestStripeWebhook_LateSuccessRevivesFailedOrder(t *testing.T) {
	s := newStripeLateSetup(t, payment.StatusFailed, order.OrderStatusFailed, true)

	code, status := s.succeeded(t)
	if code != http.StatusOK || status != "revived" {
		t.Fatalf("HTTP %d status %q, want 200 revived", code, status)
	}
	if s.orders.row.Status() != order.OrderStatusPaid {
		t.Fatalf("order = %q, want paid", s.orders.row.Status())
	}
	if s.payments.row.Status() != payment.StatusCompleted {
		t.Fatalf("payment = %q, want completed", s.payments.row.Status())
	}
	if s.paid != 1 {
		t.Fatalf("order.paid = %d, want 1", s.paid)
	}

	code, status = s.succeeded(t)
	if code != http.StatusOK || status != "already_processed" {
		t.Fatalf("duplicate: HTTP %d status %q, want already_processed", code, status)
	}
	if s.reviver.calls != 1 {
		t.Fatalf("revive calls = %d, want 1", s.reviver.calls)
	}
	if len(s.refunder.refs) != 0 {
		t.Fatalf("refunds = %d, want 0", len(s.refunder.refs))
	}
}

func TestStripeWebhook_LateSuccessRefusedRefundsOnce(t *testing.T) {
	s := newStripeLateSetup(t, payment.StatusFailed, order.OrderStatusFailed, true)
	s.reviver.err = &order.ReviveRefusedError{Reason: order.ReviveRefusedStock}

	code, status := s.succeeded(t)
	if code != http.StatusOK || status != "refunded" {
		t.Fatalf("HTTP %d status %q, want 200 refunded", code, status)
	}
	if len(s.refunder.refs) != 1 || s.refunder.refs[0] != "pi_1" || s.refunder.amounts[0] != 2500 {
		t.Fatalf("refunds = %v %v, want one full refund of pi_1", s.refunder.refs, s.refunder.amounts)
	}
	if s.payments.row.Status() != payment.StatusRefunded {
		t.Fatalf("payment = %q, want refunded", s.payments.row.Status())
	}
	if s.orders.row.Status() != order.OrderStatusFailed {
		t.Fatalf("order = %q, want failed", s.orders.row.Status())
	}
	if s.refunded != 1 || s.paid != 0 {
		t.Fatalf("payment.refunded = %d order.paid = %d, want 1 and 0", s.refunded, s.paid)
	}
	if !s.log.has(&s.log.errors, "checkout.late_payment.refunded") {
		t.Fatalf("missing error log; got %v", s.log.errors)
	}

	code, status = s.succeeded(t)
	if code != http.StatusOK || status != "already_processed" || len(s.refunder.refs) != 1 {
		t.Fatalf("duplicate: HTTP %d status %q refunds %d", code, status, len(s.refunder.refs))
	}
}

func TestStripeWebhook_CompletedPaymentOnFailedOrderRefunds(t *testing.T) {
	// A refund claim that did not finish (or money settled after the order
	// failed): the retry refunds instead of only logging.
	s := newStripeLateSetup(t, payment.StatusCompleted, order.OrderStatusFailed, true)

	code, status := s.succeeded(t)
	if code != http.StatusOK || status != "refunded" {
		t.Fatalf("HTTP %d status %q, want 200 refunded", code, status)
	}
	if len(s.refunder.refs) != 1 || s.reviver.calls != 0 {
		t.Fatalf("refunds = %d revive calls = %d, want 1 and 0", len(s.refunder.refs), s.reviver.calls)
	}
}

func TestStripeWebhook_LateSuccessNoRefunderLogs(t *testing.T) {
	s := newStripeLateSetup(t, payment.StatusFailed, order.OrderStatusFailed, false)
	s.reviver.err = &order.ReviveRefusedError{Reason: order.ReviveRefusedStoreCredit}

	code, status := s.succeeded(t)
	if code != http.StatusOK || status != "refund_unavailable" {
		t.Fatalf("HTTP %d status %q, want 200 refund_unavailable", code, status)
	}
	if s.orders.row.Status() != order.OrderStatusFailed {
		t.Fatalf("order = %q, want failed", s.orders.row.Status())
	}
	if !s.log.has(&s.log.errors, "checkout.late_payment.refund_unavailable") {
		t.Fatalf("missing error log; got %v", s.log.errors)
	}
}

func TestStripeWebhook_LateSuccessOnPendingOrderCompletes(t *testing.T) {
	// The decline compensation did not fail the order: complete the
	// payment and settle as usual, no revive.
	s := newStripeLateSetup(t, payment.StatusFailed, order.OrderStatusPending, true)

	code, status := s.succeeded(t)
	if code != http.StatusOK || status != "completed" {
		t.Fatalf("HTTP %d status %q, want 200 completed", code, status)
	}
	if s.orders.row.Status() != order.OrderStatusPaid || s.payments.row.Status() != payment.StatusCompleted {
		t.Fatalf("order %q payment %q, want paid and completed", s.orders.row.Status(), s.payments.row.Status())
	}
	if s.reviver.calls != 0 || len(s.refunder.refs) != 0 {
		t.Fatalf("revive calls %d refunds %d, want 0", s.reviver.calls, len(s.refunder.refs))
	}
}
