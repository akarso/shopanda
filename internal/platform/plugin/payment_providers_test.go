package plugin_test

import (
	"context"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type stubPaymentProvider struct {
	method payment.PaymentMethod
}

func (s *stubPaymentProvider) Method() payment.PaymentMethod { return s.method }

func (s *stubPaymentProvider) Initiate(_ context.Context, _ *payment.Payment, _ map[string]any) (payment.ProviderResult, error) {
	return payment.ProviderResult{}, nil
}

func TestApp_RegisterPaymentProvider_MultipleMethods(t *testing.T) {
	app := &plugin.App{}
	app.RegisterPaymentProvider(&stubPaymentProvider{method: payment.MethodManual})
	app.RegisterPaymentProvider(&stubPaymentProvider{method: payment.MethodStripe})

	reg := app.PaymentRegistry()
	if reg == nil || reg.Len() != 2 {
		t.Fatalf("PaymentRegistry().Len() = %d, want 2", reg.Len())
	}
}

func TestApp_RegisterPaymentProvider_RejectsDuplicateAndLateMethods(t *testing.T) {
	app := &plugin.App{}
	manual := &stubPaymentProvider{method: payment.MethodManual}
	if err := app.RegisterPaymentProvider(manual); err != nil {
		t.Fatal(err)
	}
	if err := app.RegisterPaymentProvider(manual); err == nil {
		t.Fatal("duplicate payment method accepted")
	}
	app.PaymentRegistry().Freeze()
	stripe := &stubPaymentProvider{method: payment.MethodStripe}
	if err := app.RegisterPaymentMethod(stripe, checkoutmethod.Schema{}); err == nil {
		t.Fatal("late explicit payment method accepted")
	}
	if err := app.RegisterPaymentProvider(stripe); err == nil {
		t.Fatal("late legacy payment method accepted")
	}
}
