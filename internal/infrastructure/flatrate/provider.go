package flatrate

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
)

const defaultAmount int64 = 500
const defaultTitle = "Flat Rate Shipping"

var _ shipping.Provider = (*Provider)(nil)

type Provider struct{}

func NewProvider() *Provider { return &Provider{} }

var amountField = checkoutmethod.FieldSpec{Key: "amount", Label: "Amount", Type: checkoutmethod.FieldTypeMoney, Scope: checkoutmethod.FieldScopeStore, Default: defaultAmount}

func Schema(enabled bool) checkoutmethod.Schema {
	return checkoutmethod.Schema{
		DefaultTitle: defaultTitle, DefaultSortOrder: 10, DefaultEnabled: enabled,
		Fields: []checkoutmethod.FieldSpec{amountField},
	}
}

func (*Provider) Method() shipping.ShippingMethod { return shipping.MethodFlatRate }

func (*Provider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	amount := defaultAmount
	if raw, exists := req.Fields["amount"]; exists {
		value, ok := amountField.NormalizeValue(raw)
		if !ok {
			return shipping.ShippingRate{}, fmt.Errorf("flatrate: amount must be non-negative minor units")
		}
		amount = value.(int64)
	}
	cost, err := shared.NewMoney(amount, req.Currency)
	if err != nil {
		return shipping.ShippingRate{}, fmt.Errorf("flatrate: %w", err)
	}
	return shipping.ShippingRate{ProviderRef: "flat_rate:" + req.CartID, Cost: cost, Label: defaultTitle}, nil
}
