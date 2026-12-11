package extref

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

// Method codes demonstrated by the reference plugin (Phase 20).
const (
	ShippingMethodPickup = "example_pickup"
	PaymentMethodCOD     = "example_cod"
)

// registerMethods adds one shipping and one payment method through the public SDK.
func registerMethods(h pluginsdk.Host) error {
	pickup := extapi.MethodSchema{
		DefaultTitle:     "Pickup (example)",
		DefaultSortOrder: 900,
		// On by default: once a plugin registers a shipping method the core flat rate no
		// longer defaults to enabled, and checkout needs at least one enabled method at boot.
		DefaultEnabled: true,
		Fields: []extapi.MethodField{{
			Key: "amount", Label: "Pickup fee", Type: extapi.MethodFieldMoney,
			Scope: extapi.MethodScopeStore, Default: int64(0),
		}},
	}
	if err := h.RegisterShippingMethod(ShippingMethodPickup, pickup, quotePickup); err != nil {
		return err
	}
	// Same for payments: a plugin payment method replaces the core manual default.
	cod := extapi.MethodSchema{DefaultTitle: "Cash on delivery (example)", DefaultSortOrder: 900, DefaultEnabled: true}
	if err := h.RegisterPaymentMethod(PaymentMethodCOD, cod, initiateCOD); err != nil {
		return err
	}
	if err := h.RegisterPaymentMethod(PaymentMethodInvoice, invoiceSchema(), initiateInvoice); err != nil {
		return err
	}
	return h.RegisterPublicRoute("POST /api/extref/payments/confirm", confirmHandler(h))
}

// A real plugin with a secret (API key) declares a MethodField{Secret: true, EnvVar: "X"}
// and reads os.Getenv("X") itself: secrets are never part of Fields.

// quotePickup charges the store's configured fee (minor units, zero by default).
// A rule based on the cart total (e.g. free over X) must read req.SubtotalMinor
// only when req.SubtotalKnown is true; otherwise the subtotal is not meaningful.
func quotePickup(_ context.Context, req extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
	fee, ok := req.Fields["amount"].(int64)
	if !ok {
		// Fail loudly: a copied sample must not turn a type mismatch into free shipping.
		return extapi.ShippingQuote{}, fmt.Errorf("extref: pickup fee has type %T, want int64", req.Fields["amount"])
	}
	return extapi.ShippingQuote{Ref: ShippingMethodPickup, AmountMinor: fee, Label: "Pickup"}, nil
}

// initiateCOD approves at once: the customer pays the courier.
// A real provider call would pass req.PaymentID as its idempotency key, so a retry
// after a timeout cannot charge twice; this sample makes no provider call.
func initiateCOD(_ context.Context, req extapi.PaymentRequest) (extapi.PaymentResult, error) {
	return extapi.PaymentResult{Ref: "cod-" + req.PaymentID, Approved: true}, nil
}
