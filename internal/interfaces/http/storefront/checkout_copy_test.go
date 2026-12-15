package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
)

func TestStorefrontCheckoutPaymentView_ShopperCopy(t *testing.T) {
	manual := storefrontCheckoutPaymentView(storefrontText{}, nil)
	if len(manual.Instructions) != 1 || manual.Instructions[0] != "Place the order. The confirmation page has the bank transfer details." {
		t.Fatalf("manual = %#v", manual.Instructions)
	}
	stripe := storefrontCheckoutPaymentView(storefrontText{}, stripeCopyProvider{})
	if len(stripe.Instructions) != 1 || stripe.Instructions[0] != "Place the order, then enter your card on the next page." {
		t.Fatalf("stripe = %#v", stripe.Instructions)
	}
}

type stripeCopyProvider struct{}

func (stripeCopyProvider) Method() payment.PaymentMethod { return payment.MethodStripe }
func (stripeCopyProvider) Initiate(context.Context, *payment.Payment, map[string]any) (payment.ProviderResult, error) {
	return payment.ProviderResult{}, nil
}

func TestStorefrontCheckoutPaymentView_PluginProvider(t *testing.T) {
	view := storefrontCheckoutPaymentView(storefrontText{}, pluginCopyProvider{})
	if view.Method != "payu" || view.IsManual || view.IsStripe || len(view.Instructions) != 0 {
		t.Fatalf("unexpected plugin payment view: %+v", view)
	}
	if got := storefrontCheckoutConfirmationNotice(storefrontText{}, "payu"); got != "Your order has been placed." {
		t.Fatalf("unexpected plugin confirmation: %q", got)
	}
}

type pluginCopyProvider struct{ stripeCopyProvider }

func (pluginCopyProvider) Method() payment.PaymentMethod { return "payu" }

func TestStorefrontCheckoutPaymentMethods_ExcludesDisabledMethods(t *testing.T) {
	reg := payment.NewProviderRegistry()
	if err := reg.Register(stripeCopyProvider{}, checkoutmethod.Schema{}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(pluginCopyProvider{}, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}
	methods := storefrontCheckoutPaymentMethods(storefrontText{}, reg)
	if len(methods) != 1 || methods[0].Method != "payu" || reg.DefaultMethod() != "payu" {
		t.Fatalf("unexpected checkout payment options: %+v, default=%q", methods, reg.DefaultMethod())
	}
	if _, err := reg.Resolve("stripe"); err == nil {
		t.Fatal("disabled Stripe is selectable")
	}
}
