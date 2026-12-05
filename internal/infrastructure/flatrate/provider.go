package flatrate

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
)

// Compile-time check that Provider implements shipping.Provider.
var _ shipping.Provider = (*Provider)(nil)

// Provider is the built-in flat rate shipping provider.
// It returns a fixed shipping cost regardless of order contents.
type Provider struct {
	cost shared.Money
	// anyAmount is set by NewAnyCurrencyProvider; cost is then built per request.
	anyAmount   int64
	anyCurrency bool
}

// NewProvider returns a flat rate provider that quotes only in cost's currency.
func NewProvider(cost shared.Money) *Provider {
	return &Provider{cost: cost}
}

// NewAnyCurrencyProvider returns a flat rate provider that quotes amount
// minor units in whatever currency the order uses. It is the core default
// when no plugin registers a shipping provider, so a store in any currency
// can check out out of the box.
func NewAnyCurrencyProvider(amount int64) *Provider {
	return &Provider{anyAmount: amount, anyCurrency: true}
}

// Method returns shipping.MethodFlatRate.
func (p *Provider) Method() shipping.ShippingMethod {
	return shipping.MethodFlatRate
}

// CalculateRate returns a flat shipping rate.
// Returns an error if the requested currency does not match the configured
// cost currency, unless the provider was built with NewAnyCurrencyProvider.
func (p *Provider) CalculateRate(_ context.Context, orderID string, currency string, _ int) (shipping.ShippingRate, error) {
	cost := p.cost
	if p.anyCurrency {
		c, err := shared.NewMoney(p.anyAmount, currency)
		if err != nil {
			return shipping.ShippingRate{}, fmt.Errorf("flatrate: %w", err)
		}
		cost = c
	} else if currency != p.cost.Currency() {
		return shipping.ShippingRate{}, fmt.Errorf("flatrate: unsupported currency %q", currency)
	}
	return shipping.ShippingRate{
		ProviderRef: "flat_rate:" + orderID,
		Cost:        cost,
		Label:       "Flat Rate Shipping",
	}, nil
}
