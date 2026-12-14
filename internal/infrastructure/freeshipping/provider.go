// Package freeshipping is the core "free shipping" method: it always costs nothing.
// Merchants limit it with the common settings ("free above X" is min_order_total,
// plus allowed countries), and it is off until they switch it on.
package freeshipping

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
)

const defaultTitle = "Free shipping"

var _ shipping.Provider = (*Provider)(nil)

type Provider struct{}

func NewProvider() *Provider { return &Provider{} }

// Schema has no fields of its own and is disabled by default, so a shop keeps today's
// behaviour until the merchant turns it on.
func Schema() checkoutmethod.Schema {
	return checkoutmethod.Schema{DefaultTitle: defaultTitle, DefaultSortOrder: 20, DefaultEnabled: false}
}

func (*Provider) Method() shipping.ShippingMethod { return shipping.MethodFreeShipping }

func (*Provider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	cost, err := shared.NewMoney(0, req.Currency)
	if err != nil {
		return shipping.ShippingRate{}, fmt.Errorf("freeshipping: %w", err)
	}
	return shipping.ShippingRate{ProviderRef: "free_shipping:" + req.CartID, Cost: cost, Label: defaultTitle}, nil
}
