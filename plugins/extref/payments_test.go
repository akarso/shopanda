package extref_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/pluginsdk"
	"github.com/akarso/shopanda/plugins/extref"
)

type backend struct {
	p     *payment.Payment
	calls []string
}

func (b *backend) FindPayment(context.Context, string) (*payment.Payment, error) { return b.p, nil }
func (b *backend) ApplyPayment(_ context.Context, _ string, _ *payment.Payment, success bool, d string) (string, error) {
	if success {
		b.calls = append(b.calls, "paid:"+d)
	} else {
		b.calls = append(b.calls, "failed")
	}
	return "accepted", nil
}

func confirm(t *testing.T, h http.Handler, token string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/extref/payments/confirm", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if token != "" {
		r.Header.Set("X-Extref-Token", token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestInvoice_InitiateIsPendingWithRef(t *testing.T) {
	res, err := extref.InitiateInvoiceForTest("p1")
	if err != nil || !res.Pending || res.Approved || res.Ref != "inv-p1" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestConfirmRoute_AuthAndSettle(t *testing.T) {
	app := &plugin.App{}
	amount, _ := shared.NewMoney(900, "PLN")
	p, _ := payment.NewPayment("p1", "o1", extref.PaymentMethodInvoice, amount)
	b := &backend{p: &p}
	if err := app.BindPaymentsPort(b); err != nil {
		t.Fatal(err)
	}
	pl := extref.New()
	h := pluginsdk.AsHostFor(app, pl.Name())
	app.RecordNeedsFor(pl.Name(), plugin.CapPayments)
	if err := pl.Init(h); err != nil {
		t.Fatal(err)
	}
	handler := extref.ConfirmHandlerForTest(h)
	form := url.Values{"payment_id": {"p1"}, "status": {"paid"}, "provider_ref": {"r1"}, "amount_minor": {"900"}, "currency": {"PLN"}}

	t.Setenv(extref.PaymentTokenEnv, "")
	if w := confirm(t, handler, "x", form); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured = %d", w.Code)
	}
	t.Setenv(extref.PaymentTokenEnv, "s3cret")
	if w := confirm(t, handler, "wrong", form); w.Code != http.StatusForbidden {
		t.Fatalf("wrong token = %d", w.Code)
	}
	if w := confirm(t, handler, "", form); w.Code != http.StatusForbidden {
		t.Fatalf("no token = %d", w.Code)
	}
	if len(b.calls) != 0 {
		t.Fatalf("unauthenticated call reached the port: %v", b.calls)
	}
	if w := confirm(t, handler, "s3cret", form); w.Code != http.StatusNoContent {
		t.Fatalf("paid = %d", w.Code)
	}
	if w := confirm(t, handler, "s3cret", url.Values{"payment_id": {"p1"}, "status": {"bogus"}}); w.Code != http.StatusBadRequest {
		t.Fatalf("bad status = %d", w.Code)
	}
	if len(b.calls) != 1 || b.calls[0] != "paid:r1" {
		t.Fatalf("calls=%v", b.calls)
	}
}
