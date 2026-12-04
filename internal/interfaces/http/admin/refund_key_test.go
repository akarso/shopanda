package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/infrastructure/stripepay"
)

// PR-1922 (F10): the admin full refund is named full:<payment id>, so Stripe
// sees refund:<payment_intent>:full:<payment id> as the idempotency key.
func TestRefund_FullRefundIdempotencyKey(t *testing.T) {
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Idempotency-Key")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": "re_full", "status": "succeeded"})
	}))
	defer srv.Close()
	provider, err := stripepay.NewProvider("sk_test_123", stripepay.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	py := seedCompletedPayment(t)
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) { return py, nil },
	}
	mux := refundSetup(repo, provider)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 5000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if want := "refund:pi_existing_123:full:pay-ref-1"; key != want {
		t.Fatalf("Idempotency-Key = %q, want %q", key, want)
	}
}
