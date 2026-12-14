package payment_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
)

func TestPaymentMethod_IsCore(t *testing.T) {
	for _, m := range []payment.PaymentMethod{payment.MethodManual, payment.MethodStripe} {
		if !m.IsCore() {
			t.Errorf("%s: want core", m)
		}
	}
	for _, m := range []payment.PaymentMethod{"example_invoice", "payu", ""} {
		if m.IsCore() {
			t.Errorf("%q: want not core", m)
		}
	}
}
