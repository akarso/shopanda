package pricing

import (
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// PricingContext is the central object passed through the pricing pipeline.
type PricingContext struct {
	Currency string

	Items []PricingItem

	Subtotal       shared.Money
	DiscountsTotal shared.Money
	TaxTotal       shared.Money
	FeesTotal      shared.Money
	GrandTotal     shared.Money

	Adjustments []Adjustment

	Meta map[string]interface{}
}

// NewPricingContext creates a PricingContext for the given currency.
// All monetary fields are initialised to zero in that currency.
func NewPricingContext(currency string) (PricingContext, error) {
	zero, err := shared.Zero(currency)
	if err != nil {
		return PricingContext{}, fmt.Errorf("pricing context: %w", err)
	}
	return PricingContext{
		Currency:       currency,
		Subtotal:       zero,
		DiscountsTotal: zero,
		TaxTotal:       zero,
		FeesTotal:      zero,
		GrandTotal:     zero,
		Meta:           make(map[string]interface{}),
	}, nil
}

// PricingItem represents a single line item in the pricing context.
type PricingItem struct {
	VariantID string
	Quantity  int

	UnitPrice shared.Money
	Total     shared.Money

	Adjustments []Adjustment

	// CartDiscount is this line's share of the cart-level discount
	// adjustments (PricingContext.Adjustments), set by
	// CartDiscountSplitStep. It is not an adjustment: FinalizeStep still
	// counts the cart-level adjustment once. Zero before the split runs.
	CartDiscount shared.Money
}

// NetTotal returns Total minus the line's discount adjustments minus its
// CartDiscount share, never below zero. This is the line's tax base.
func (i PricingItem) NetTotal() (shared.Money, error) {
	net, err := i.discountedTotal()
	if err != nil {
		return shared.Money{}, err
	}
	if i.CartDiscount.Currency() == "" || i.CartDiscount.IsZero() {
		return net, nil
	}
	net, err = net.Sub(i.CartDiscount)
	if err != nil {
		return shared.Money{}, err
	}
	return floorZero(net)
}

// discountedTotal returns Total minus the line's discount adjustments,
// never below zero.
func (i PricingItem) discountedTotal() (shared.Money, error) {
	net := i.Total
	for _, adj := range i.Adjustments {
		if adj.Type != AdjustmentDiscount {
			continue
		}
		reduced, err := net.Sub(adj.Amount)
		if err != nil {
			return shared.Money{}, err
		}
		net = reduced
	}
	return floorZero(net)
}

func floorZero(m shared.Money) (shared.Money, error) {
	if m.IsNegative() {
		return shared.Zero(m.Currency())
	}
	return m, nil
}

// NewPricingItem creates a PricingItem with the required fields.
// Total is computed as UnitPrice * Quantity.
func NewPricingItem(variantID string, qty int, unitPrice shared.Money) (PricingItem, error) {
	if variantID == "" {
		return PricingItem{}, errors.New("pricing item: variant id must not be empty")
	}
	if qty <= 0 {
		return PricingItem{}, errors.New("pricing item: quantity must be greater than zero")
	}
	total, err := unitPrice.MulChecked(int64(qty))
	if err != nil {
		return PricingItem{}, fmt.Errorf("pricing item: compute total: %w", err)
	}
	return PricingItem{
		VariantID: variantID,
		Quantity:  qty,
		UnitPrice: unitPrice,
		Total:     total,
	}, nil
}
