package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
)

func TestStorefrontCheckoutPaymentView_ShopperCopy(t *testing.T) {
	manual := storefrontCheckoutPaymentView(nil)
	if len(manual.Instructions) != 1 || manual.Instructions[0] != "Place the order. The confirmation page has the bank transfer details." {
		t.Fatalf("manual = %#v", manual.Instructions)
	}
	stripe := storefrontCheckoutPaymentView(stripeCopyProvider{})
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
	view := storefrontCheckoutPaymentView(pluginCopyProvider{})
	if view.Method != "payu" || view.IsManual || view.IsStripe || len(view.Instructions) != 0 {
		t.Fatalf("unexpected plugin payment view: %+v", view)
	}
	if got := storefrontCheckoutConfirmationNotice("payu"); got != "Your order has been placed." {
		t.Fatalf("unexpected plugin confirmation: %q", got)
	}
}

type pluginCopyProvider struct{ stripeCopyProvider }

func (pluginCopyProvider) Method() payment.PaymentMethod { return "payu" }
