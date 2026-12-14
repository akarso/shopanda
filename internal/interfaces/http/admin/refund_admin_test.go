package admin_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// ── mock refunder ───────────────────────────────────────────────────────

type mockRefunder struct {
	refundFn func(ctx context.Context, providerRef string, amount int64, currency string) (payment.RefundResult, error)
	refs     []string
}

func (m *mockRefunder) Refund(ctx context.Context, providerRef string, amount int64, currency, reference string) (payment.RefundResult, error) {
	m.refs = append(m.refs, reference)
	if m.refundFn != nil {
		return m.refundFn(ctx, providerRef, amount, currency)
	}
	return payment.RefundResult{ProviderRef: "re_mock"}, nil
}

// ── helpers ─────────────────────────────────────────────────────────────

func refundSetup(repo payment.PaymentRepository, refunder payment.Refunder) *http.ServeMux {
	bus := event.NewBus(refundTestLogger())
	h := admin.NewRefundHandler(repo, func(method payment.PaymentMethod) (payment.Refunder, bool) {
		return refunder, method == payment.MethodStripe
	}, bus)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/admin/orders/{orderId}/refund", h.Refund())
	return mux
}

func seedCompletedPayment(t *testing.T) *payment.Payment {
	t.Helper()
	amt := shared.MustNewMoney(5000, "EUR")
	p, err := payment.NewPayment("pay-ref-1", "ord-1", payment.MethodStripe, amt)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Complete("pi_existing_123"); err != nil {
		t.Fatal(err)
	}
	return &p
}

// ── success ─────────────────────────────────────────────────────────────

func TestRefund_Success(t *testing.T) {
	py := seedCompletedPayment(t)
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, orderID string) (*payment.Payment, error) {
			if orderID == "ord-1" {
				return py, nil
			}
			return nil, nil
		},
	}
	refunder := &mockRefunder{}
	mux := refundSetup(repo, refunder)

	body := `{"amount": 5000}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(body))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if py.Status() != payment.StatusRefunded {
		t.Errorf("payment status = %v, want refunded", py.Status())
	}

	resp := parseRefundBody(t, rec)
	data := resp["data"].(map[string]interface{})
	refund := data["refund"].(map[string]interface{})
	if refund["provider_ref"] != "re_mock" {
		t.Errorf("provider_ref = %v, want re_mock", refund["provider_ref"])
	}
}

// ── validation errors ───────────────────────────────────────────────────

func TestRefund_InvalidBody(t *testing.T) {
	mux := refundSetup(&mockPaymentRepo{}, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader("not json"))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

func TestRefund_ZeroAmount(t *testing.T) {
	mux := refundSetup(&mockPaymentRepo{}, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 0}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

func TestRefund_PaymentNotFound(t *testing.T) {
	repo := &mockPaymentRepo{} // FindByOrderID returns nil, nil
	mux := refundSetup(repo, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 1000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestRefund_PartialRefundRejected(t *testing.T) {
	py := seedCompletedPayment(t) // amount = 5000
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) {
			return py, nil
		},
	}
	mux := refundSetup(repo, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 2000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

func TestRefund_AmountExceedsPayment(t *testing.T) {
	py := seedCompletedPayment(t) // amount = 5000
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) {
			return py, nil
		},
	}
	mux := refundSetup(repo, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 9999}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

func TestRefund_NoProviderRef(t *testing.T) {
	// Pending payment has no ProviderRef set.
	amt := shared.MustNewMoney(5000, "EUR")
	py, _ := payment.NewPayment("pay-1", "ord-1", payment.MethodStripe, amt)
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) {
			return &py, nil
		},
	}
	mux := refundSetup(repo, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 1000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

func TestRefund_ProviderMismatch(t *testing.T) {
	amt := shared.MustNewMoney(5000, "EUR")
	py, err := payment.NewPayment("pay-manual-1", "ord-1", payment.MethodManual, amt)
	if err != nil {
		t.Fatal(err)
	}
	if err := py.Complete("manual:pay-manual-1"); err != nil {
		t.Fatal(err)
	}
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) {
			return &py, nil
		},
	}
	refunder := &mockRefunder{
		refundFn: func(_ context.Context, _ string, _ int64, _ string) (payment.RefundResult, error) {
			t.Fatal("refunder should not be called for non-Stripe payment")
			return payment.RefundResult{}, nil
		},
	}
	mux := refundSetup(repo, refunder)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 5000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

func TestRefund_RefunderError(t *testing.T) {
	py := seedCompletedPayment(t)
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) {
			return py, nil
		},
	}
	refunder := &mockRefunder{
		refundFn: func(_ context.Context, _ string, _ int64, _ string) (payment.RefundResult, error) {
			return payment.RefundResult{}, errors.New("stripe: charge already refunded")
		},
	}
	mux := refundSetup(repo, refunder)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 5000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
}

func TestRefund_NotCompleted(t *testing.T) {
	// Payment is already refunded — status check catches it before provider call.
	amt := shared.MustNewMoney(5000, "EUR")
	py, _ := payment.NewPayment("pay-1", "ord-1", payment.MethodStripe, amt)
	_ = py.Complete("pi_123")
	_ = py.Refund() // now refunded — can't refund again
	repo := &mockPaymentRepo{
		findByOrderFn: func(_ context.Context, _ string) (*payment.Payment, error) {
			return &py, nil
		},
	}
	mux := refundSetup(repo, &mockRefunder{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount": 5000}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

// ── store credit back on full refund (PR-2104) ──────────────────────────

type fakeFullRefundCredit struct {
	plan        returnsApp.FullRefundCredit
	planErr     error
	restoreErrs int
	steps       *[]string
}

func (f *fakeFullRefundCredit) FullRefundCredit(_ context.Context, orderID string) (returnsApp.FullRefundCredit, error) {
	*f.steps = append(*f.steps, "plan:"+orderID)
	return f.plan, f.planErr
}

func (f *fakeFullRefundCredit) RestoreFullRefundCredit(_ context.Context, c returnsApp.FullRefundCredit, paymentID string) error {
	if f.restoreErrs > 0 {
		f.restoreErrs--
		*f.steps = append(*f.steps, "restore-failed")
		return errors.New("ledger down")
	}
	*f.steps = append(*f.steps, "restore:"+paymentID)
	return nil
}

func storeCreditRefundSetup(t *testing.T, credit *fakeFullRefundCredit) (*payment.Payment, *mockRefunder, *[]string, http.Handler) {
	t.Helper()
	steps := &[]string{}
	credit.steps = steps
	py := seedCompletedPayment(t)
	repo := &mockPaymentRepo{
		findByOrderFn: func(context.Context, string) (*payment.Payment, error) { return py, nil },
		updateStatusFn: func(context.Context, *payment.Payment, time.Time) error {
			*steps = append(*steps, "status:"+string(py.Status()))
			return nil
		},
	}
	refunder := &mockRefunder{refundFn: func(context.Context, string, int64, string) (payment.RefundResult, error) {
		*steps = append(*steps, "provider")
		return payment.RefundResult{ProviderRef: "re_mock"}, nil
	}}
	h := admin.NewRefundHandler(repo, func(method payment.PaymentMethod) (payment.Refunder, bool) {
		return refunder, method == payment.MethodStripe
	}, event.NewBus(refundTestLogger())).WithStoreCredit(credit)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/admin/orders/{orderId}/refund", h.Refund())
	return py, refunder, steps, mux
}

func postFullRefund(h http.Handler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount":5000}`)))
	return rec
}

func TestRefund_GivesStoreCreditBack(t *testing.T) {
	credit := &fakeFullRefundCredit{plan: returnsApp.FullRefundCredit{
		OrderID: "ord-1", CustomerID: "c1", Amount: shared.MustNewMoney(400, "EUR")}}
	py, _, steps, mux := storeCreditRefundSetup(t, credit)

	rec := postFullRefund(mux)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	want := []string{"plan:ord-1", "provider", "restore:pay-ref-1", "status:refunded"}
	if strings.Join(*steps, ",") != strings.Join(want, ",") {
		t.Fatalf("steps = %v, want %v", *steps, want)
	}
	if py.Status() != payment.StatusRefunded {
		t.Errorf("payment status = %v, want refunded", py.Status())
	}
	refund := parseRefundBody(t, rec)["data"].(map[string]interface{})["refund"].(map[string]interface{})
	if refund["store_credit_amount"] != float64(400) {
		t.Errorf("store_credit_amount = %v, want 400", refund["store_credit_amount"])
	}
}

func TestRefund_StoreCreditFailureKeepsPaymentForRetry(t *testing.T) {
	credit := &fakeFullRefundCredit{restoreErrs: 1, plan: returnsApp.FullRefundCredit{
		OrderID: "ord-1", CustomerID: "c1", Amount: shared.MustNewMoney(400, "EUR")}}
	py, refunder, steps, mux := storeCreditRefundSetup(t, credit)

	if rec := postFullRefund(mux); rec.Code != http.StatusInternalServerError {
		t.Fatalf("first status = %d, want 500; body: %s", rec.Code, rec.Body.String())
	}
	if py.Status() != payment.StatusCompleted {
		t.Fatalf("payment status after credit failure = %v, want completed", py.Status())
	}
	if rec := postFullRefund(mux); rec.Code != http.StatusOK {
		t.Fatalf("retry status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if len(refunder.refs) != 2 || refunder.refs[0] != "full:pay-ref-1" || refunder.refs[1] != "full:pay-ref-1" {
		t.Fatalf("provider refs = %v, want the same full refund reference twice", refunder.refs)
	}
	want := []string{"plan:ord-1", "provider", "restore-failed", "plan:ord-1", "provider", "restore:pay-ref-1", "status:refunded"}
	if strings.Join(*steps, ",") != strings.Join(want, ",") {
		t.Fatalf("steps = %v, want %v", *steps, want)
	}
}

func TestRefund_StoreCreditRefusedBeforeProvider(t *testing.T) {
	credit := &fakeFullRefundCredit{planErr: apperror.Validation("order paid with store credit has no customer to give the store credit back to")}
	py, refunder, _, mux := storeCreditRefundSetup(t, credit)

	if rec := postFullRefund(mux); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body: %s", rec.Code, rec.Body.String())
	}
	if len(refunder.refs) != 0 || py.Status() != payment.StatusCompleted {
		t.Fatalf("money moved: provider %v, payment %v", refunder.refs, py.Status())
	}
}

func TestRefund_UsesPluginPaymentRefunder(t *testing.T) {
	py := seedCompletedPayment(t)
	py.Method = "payu"
	repo := &mockPaymentRepo{findByOrderFn: func(context.Context, string) (*payment.Payment, error) { return py, nil }}
	stripe, payu := &mockRefunder{}, &mockRefunder{}
	handler := admin.NewRefundHandler(repo, func(method payment.PaymentMethod) (payment.Refunder, bool) {
		switch method {
		case "payu":
			return payu, true
		case payment.MethodStripe:
			return stripe, true
		default:
			return nil, false
		}
	}, event.NewBus(refundTestLogger()))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/orders/ord-1/refund", strings.NewReader(`{"amount":5000}`))
	req.SetPathValue("orderId", "ord-1")
	rec := httptest.NewRecorder()
	handler.Refund().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(payu.refs) != 1 || len(stripe.refs) != 0 {
		t.Fatalf("refund status=%d, PayU=%v, Stripe=%v; body=%s", rec.Code, payu.refs, stripe.refs, rec.Body.String())
	}
}
