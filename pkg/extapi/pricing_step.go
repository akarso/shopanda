package extapi

import "context"

// AdjustmentType classifies a price adjustment.
//
// AdjustmentFee (cart-level via AddAdjustment or line-level via
// AddItemAdjustment) adds to Fees() and GrandTotal(). Checkout charges the
// fee total as the order's fee amount (PR-1927). Core tax does not tax fees:
// a step that needs VAT on its fee adds a matching AdjustmentTax, which goes
// into the order tax total. The fee total must not be negative (checkout
// refuses the order); use AdjustmentDiscount to lower a price.
type AdjustmentType string

const (
	AdjustmentDiscount AdjustmentType = "discount"
	AdjustmentTax      AdjustmentType = "tax"
	AdjustmentFee      AdjustmentType = "fee"
)

// PricingAdjustment is a public price adjustment (fee, tax, discount).
type PricingAdjustment struct {
	Type        AdjustmentType
	Code        string
	Description string
	Amount      Money
	Included    bool
	Meta        map[string]interface{}
}

// PricingLine is one cart line in a pricing pass.
type PricingLine struct {
	VariantID string
	Quantity  int
	UnitPrice Money
	Total     Money
	// Adjustments are the line-level adjustments applied so far via
	// AddItemAdjustment (e.g. a per-line tax or discount). Cart-level
	// adjustments (AddAdjustment) are not included here — see Adjustments().
	Adjustments []PricingAdjustment
	// CartDiscount is this line's share of the cart-level discount
	// adjustments, set by the core "cart_discount_split" step (after
	// "cart_promotions", before "tax"). Zero before that step. It is not an
	// adjustment: the cart-level discount is still counted once in
	// Discounts(). Read-only in the view.
	CartDiscount Money
}

// NetTotal returns Total minus the line's discount adjustments minus
// CartDiscount, never below zero. Core tax uses it as the line's tax base;
// a replacement tax calculator should do the same.
func (l PricingLine) NetTotal() (Money, error) {
	net := l.Total
	for _, adj := range l.Adjustments {
		if adj.Type != AdjustmentDiscount {
			continue
		}
		reduced, err := net.Sub(adj.Amount)
		if err != nil {
			return Money{}, err
		}
		net = reduced
	}
	if net.IsNegative() {
		net = Money{amount: 0, currency: net.currency}
	}
	if l.CartDiscount.IsZero() {
		return net, nil
	}
	reduced, err := net.Sub(l.CartDiscount)
	if err != nil {
		return Money{}, err
	}
	if reduced.IsNegative() {
		return Money{amount: 0, currency: reduced.currency}, nil
	}
	return reduced, nil
}

// PricingContext is the mutable view plugins use in pricing steps.
// Core adapts this to the domain pipeline context.
type PricingContext interface {
	Currency() string
	// Items returns the current cart lines, including any line-level
	// adjustments already applied by earlier steps (see PricingLine.Adjustments).
	Items() []PricingLine
	// Adjustments returns cart-level price adjustments applied so far via
	// AddAdjustment (not line-level adjustments — see Items()).
	Adjustments() []PricingAdjustment
	AddAdjustment(adj PricingAdjustment) error
	// AddItemAdjustment appends adj to the line at index (as returned by
	// Items()), contributing to pipeline totals (e.g. TaxTotal) without
	// replacing the cart-level Adjustments slice. index must be in range.
	AddItemAdjustment(index int, adj PricingAdjustment) error
	// SetItemPrice replaces the unit price and total for the line at index
	// (e.g. a group/tier price override, or an inclusive-tax total rebase).
	// Pass the line's current UnitPrice to leave it unchanged.
	SetItemPrice(index int, unitPrice, total Money) error

	// Subtotal, Discounts, Tax, Fees, and GrandTotal return the pipeline's
	// running totals as computed so far. These are populated by the core
	// finalize step, which typically runs last — a step registered before
	// finalize sees zero-valued totals (in this context's Currency) here;
	// register "after:finalize" (where supported) or recompute from Items()
	// if a step needs the running total mid-pipeline.
	Subtotal() Money
	Discounts() Money
	Tax() Money
	Fees() Money
	GrandTotal() Money

	MetaGet(key string) (interface{}, bool)
	MetaSet(key string, value interface{})
}

// PricingStep is the public pricing pipeline step contract.
type PricingStep interface {
	Name() string
	Apply(ctx context.Context, pctx PricingContext) error
}
