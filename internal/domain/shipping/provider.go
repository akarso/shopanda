package shipping

import (
	"context"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// ShippingRate represents a rate quote from a shipping provider.
type ShippingRate struct {
	ProviderRef string // provider-specific identifier for the rate
	Cost        shared.Money
	Label       string // human-readable label (e.g. "Standard Shipping")
}

// QuoteRequest carries the cart facts available when quoting shipping.
type QuoteRequest struct {
	CartID    string
	Currency  string
	ItemCount int
	// Country is the destination country code and SubtotalMinor the cart subtotal
	// after discounts (minor units of Currency), as known at checkout quote time.
	Country       string
	SubtotalMinor int64
	// SubtotalKnown is false when the caller has no cart total (rate preview) or in
	// another currency; SubtotalMinor is then meaningless, not a real zero.
	SubtotalKnown bool
	Fields        map[string]any
}

// Provider defines the interface for shipping rate calculation.
type Provider interface {
	// Method returns the shipping method this provider handles.
	Method() ShippingMethod

	// CalculateRate returns a shipping rate for the given order context.
	// Returns a non-nil error only for system-level failures. During checkout
	// the rate is quoted before the order exists (quote_shipping, PR-1913), so
	// orderID is the cart id there. Cost is the net charge; checkout adds VAT
	// at the order's main rate.
	CalculateRate(ctx context.Context, req QuoteRequest) (ShippingRate, error)
}
