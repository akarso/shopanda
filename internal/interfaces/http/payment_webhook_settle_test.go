package http_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/webhook"
	shophttp "github.com/akarso/shopanda/internal/interfaces/http"
	"github.com/akarso/shopanda/internal/platform/event"
)

// settleOrderStore is a stateful one-order store with the postgres
// compare-and-set status rule (PR-1902).
type settleOrderStore struct {
	row    order.Order
	casErr error
}

func newSettleOrderStore(t *testing.T, status order.OrderStatus) *settleOrderStore {
	t.Helper()
	item, err := order.NewItem("v-1", "SKU-1", "Shirt", 1, shared.MustNewMoney(2500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetStatusFromDB(string(status)); err != nil {
		t.Fatalf("SetStatusFromDB: %v", err)
	}
	return &settleOrderStore{row: o}
}

func (s *settleOrderStore) FindByID(_ context.Context, id string) (*order.Order, error) {
	if s.row.ID != id {
		return nil, nil
	}
	cp := s.row
	return &cp, nil
}

func (s *settleOrderStore) UpdateStatusIf(_ context.Context, o *order.Order, expected order.OrderStatus) (bool, error) {
	if s.casErr != nil {
		return false, s.casErr
	}
	if s.row.ID != o.ID || s.row.Status() != expected {
		return false, nil
	}
	s.row = *o
	return true, nil
}

func paymentRepoFor(py *payment.Payment) *mockPaymentRepo {
	return &mockPaymentRepo{
		findByIDFn: func(_ context.Context, id string) (*payment.Payment, error) {
			if id == py.ID {
				return py, nil
			}
			return nil, nil
		},
	}
}

func settleWebhookMux(t *testing.T, py *payment.Payment, store *settleOrderStore) (*http.ServeMux, *int) {
	t.Helper()
	bus := event.NewBus(webhookTestLogger())
	paid := 0
	bus.On(order.EventOrderPaid, func(context.Context, event.Event) error {
		paid++
		return nil
	})
	settler := orderapp.NewPaymentSettler(store, store, bus, webhookTestLogger())
	h := shophttp.NewPaymentWebhookHandler(paymentRepoFor(py), bus, webhook.NewHMACVerifier(nil, webhook.AllowUnsignedManual())).
		WithPaymentSettler(settler)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/payments/webhook/{provider}", h.Handle())
	return mux, &paid
}

func postManualWebhook(mux *http.ServeMux, success bool) *httptest.ResponseRecorder {
	body := `{"payment_id":"pay-1","provider_ref":"ref-1","success":false}`
	if success {
		body = `{"payment_id":"pay-1","provider_ref":"ref-1","success":true}`
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/payments/webhook/manual", strings.NewReader(body))
	mux.ServeHTTP(rec, req)
	return rec
}

func TestPaymentWebhook_SuccessMarksOrderPaid(t *testing.T) {
	py := seedPendingPayment(t)
	store := newSettleOrderStore(t, order.OrderStatusPending)
	mux, paid := settleWebhookMux(t, py, store)

	rec := postManualWebhook(mux, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if store.row.Status() != order.OrderStatusPaid {
		t.Fatalf("order status = %q, want paid", store.row.Status())
	}
	if *paid != 1 {
		t.Fatalf("order.paid count = %d, want 1", *paid)
	}

	// Provider retry: already_processed republishes, order stays paid.
	rec = postManualWebhook(mux, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if store.row.Status() != order.OrderStatusPaid || *paid != 2 {
		t.Fatalf("after retry: status = %q, paid = %d; want paid, 2", store.row.Status(), *paid)
	}
}

func TestPaymentWebhook_FailureLeavesOrderPending(t *testing.T) {
	py := seedPendingPayment(t)
	store := newSettleOrderStore(t, order.OrderStatusPending)
	mux, paid := settleWebhookMux(t, py, store)

	rec := postManualWebhook(mux, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if store.row.Status() != order.OrderStatusPending || *paid != 0 {
		t.Fatalf("status = %q, paid = %d; want pending, 0", store.row.Status(), *paid)
	}
}

func TestPaymentWebhook_SuccessOnFailedOrderDoesNotReopen(t *testing.T) {
	py := seedPendingPayment(t)
	store := newSettleOrderStore(t, order.OrderStatusFailed)
	mux, paid := settleWebhookMux(t, py, store)

	rec := postManualWebhook(mux, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if store.row.Status() != order.OrderStatusFailed || *paid != 0 {
		t.Fatalf("status = %q, paid = %d; want failed, 0", store.row.Status(), *paid)
	}
}

func TestPaymentWebhook_OrderPersistErrorReturns500(t *testing.T) {
	py := seedPendingPayment(t)
	store := newSettleOrderStore(t, order.OrderStatusPending)
	store.casErr = errors.New("db down")
	mux, _ := settleWebhookMux(t, py, store)

	rec := postManualWebhook(mux, true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 so the provider retries; body: %s", rec.Code, rec.Body.String())
	}
	if py.Status() != payment.StatusCompleted {
		t.Fatalf("payment status = %v, want completed", py.Status())
	}
}

func TestStripeWebhook_SucceededMarksOrderPaid(t *testing.T) {
	py := seedStripePayment(t)
	store := newSettleOrderStore(t, order.OrderStatusPending)
	bus := event.NewBus(webhookTestLogger())
	settler := orderapp.NewPaymentSettler(store, store, bus, webhookTestLogger())
	h := shophttp.NewStripeWebhookHandler(paymentRepoFor(py), bus, testStripeWebhookSecret).
		WithPaymentSettler(settler)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/payments/webhook/stripe", h.Handle())

	body := stripeEvent("payment_intent.succeeded", "pi_test_123", py.ID)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/payments/webhook/stripe", strings.NewReader(string(body)))
	req.Header.Set("Stripe-Signature", stripeSignatureHeader(testStripeWebhookSecret, body))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if store.row.Status() != order.OrderStatusPaid {
		t.Fatalf("order status = %q, want paid", store.row.Status())
	}
}
