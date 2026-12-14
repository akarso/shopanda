// Package weightrate is the core "shipping by weight" method (PR-2011): the price
// comes from the rate tiers of the shipping zone that lists the destination
// country, matched by cart weight. It is off until the merchant turns it on.
package weightrate

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shipping"
)

const defaultTitle = "Shipping by weight"

var _ shipping.Provider = (*Provider)(nil)

// Provider quotes from zone rate tiers.
type Provider struct {
	zones shipping.ZoneRepository
}

// NewProvider panics on a nil repository: boot wiring always has one.
func NewProvider(zones shipping.ZoneRepository) *Provider {
	if zones == nil {
		panic("weightrate: zone repository must not be nil")
	}
	return &Provider{zones: zones}
}

// Schema has no fields of its own (tiers live on zones) and is disabled by default.
func Schema() checkoutmethod.Schema {
	return checkoutmethod.Schema{DefaultTitle: defaultTitle, DefaultSortOrder: 30, DefaultEnabled: false}
}

// Method returns shipping.MethodWeightBased.
func (*Provider) Method() shipping.ShippingMethod { return shipping.MethodWeightBased }

// CalculateRate returns shipping.ErrNoRate when the weight is unknown (never priced
// as zero) or no zone/tier applies; repository failures are real errors.
func (p *Provider) CalculateRate(ctx context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	if !req.WeightKnown || req.Country == "" {
		return shipping.ShippingRate{}, shipping.ErrNoRate
	}
	zones, err := p.zones.ListZones(ctx)
	if err != nil {
		return shipping.ShippingRate{}, fmt.Errorf("weightrate: list zones: %w", err)
	}
	tiersFor := func(zoneID string) ([]shipping.RateTier, error) {
		tiers, err := p.zones.ListRateTiers(ctx, zoneID)
		if err != nil {
			return nil, fmt.Errorf("weightrate: list rate tiers: %w", err)
		}
		return tiers, nil
	}
	zone, tier, err := shipping.WeightRate(zones, tiersFor, req.Country, req.Currency, req.WeightGrams)
	if err != nil {
		return shipping.ShippingRate{}, err
	}
	return shipping.ShippingRate{
		ProviderRef: "weight_based:" + zone.ID + ":" + tier.ID,
		Cost:        tier.Price,
		Label:       defaultTitle,
	}, nil
}
