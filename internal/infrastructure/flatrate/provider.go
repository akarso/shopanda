package flatrate

import (
	"context"
	"fmt"
	"math"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
)

const defaultAmount int64 = 500
const defaultTitle = "Flat Rate Shipping"

var _ shipping.Provider = (*Provider)(nil)

type Provider struct{}

func NewProvider() *Provider { return &Provider{} }

// Price types of the flat rate: one charge per order, or per unit in the cart.
const (
	PricePerOrder = "per_order"
	PricePerItem  = "per_item"
)

var amountField = checkoutmethod.FieldSpec{Key: "amount", Label: "Amount", Type: checkoutmethod.FieldTypeMoney, Scope: checkoutmethod.FieldScopeStore, Default: defaultAmount}

// priceTypeField decides what amount means. The default keeps the behaviour of a flat
// rate before the field existed.
var priceTypeField = checkoutmethod.FieldSpec{Key: "price_type", Label: "Price type", Type: checkoutmethod.FieldTypeSelect, Options: []string{PricePerOrder, PricePerItem}, Scope: checkoutmethod.FieldScopeStore, Default: PricePerOrder}

func Schema(enabled bool) checkoutmethod.Schema {
	return checkoutmethod.Schema{
		DefaultTitle: defaultTitle, DefaultSortOrder: 10, DefaultEnabled: enabled,
		Fields: []checkoutmethod.FieldSpec{amountField, priceTypeField},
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
	if raw, exists := req.Fields["price_type"]; exists {
		value, ok := priceTypeField.NormalizeValue(raw)
		if !ok {
			return shipping.ShippingRate{}, fmt.Errorf("flatrate: price_type must be %s or %s", PricePerOrder, PricePerItem)
		}
		if value.(string) == PricePerItem {
			units := int64(req.ItemCount)
			if units < 1 {
				// No hidden default: the caller must say how many units it is quoting.
				return shipping.ShippingRate{}, fmt.Errorf("flatrate: per_item needs a positive item count")
			}
			if amount > math.MaxInt64/units {
				return shipping.ShippingRate{}, fmt.Errorf("flatrate: per-item amount overflows")
			}
			amount *= units
		}
	}
	cost, err := shared.NewMoney(amount, req.Currency)
	if err != nil {
		return shipping.ShippingRate{}, fmt.Errorf("flatrate: %w", err)
	}
	return shipping.ShippingRate{ProviderRef: "flat_rate:" + req.CartID, Cost: cost, Label: defaultTitle}, nil
}
