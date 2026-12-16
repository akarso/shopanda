package checkout

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// ShippingQuoteMetaKey holds the *ShippingQuote set by QuoteShippingStep.
// CreateOrderStep charges it; SelectShippingStep records the shipment at
// the same cost.
const ShippingQuoteMetaKey = "shipping_quote"

// ShippingQuote is the shipping charge priced before the order exists
// (PR-1913, D7). Required false means the cart ships nothing: Amount and
// TaxAmount are zero and no shipment is created.
type ShippingQuote struct {
	Required   bool
	Method     shipping.ShippingMethod
	Rate       shipping.ShippingRate
	Amount     shared.Money
	TaxAmount  shared.Money
	TaxRateBps int
}

// QuoteShippingStep prices the selected shipping method and its VAT at the
// order's main rate, before create_order. It runs after recalculate_pricing
// (the main rate comes from the priced lines) and before reserve_inventory,
// so an unavailable method fails before stock is held or an order exists.
type QuoteShippingStep struct {
	availability *checkoutmethod.Availability
}

// NewQuoteShippingStep creates a QuoteShippingStep.
func NewQuoteShippingStep(availability *checkoutmethod.Availability) *QuoteShippingStep {
	if availability == nil {
		panic("checkout: shipping availability is required")
	}
	return &QuoteShippingStep{availability: availability}
}

func (s *QuoteShippingStep) Name() string { return "quote_shipping" }

func (s *QuoteShippingStep) Execute(ctx context.Context, cctx *Context) error {
	if cctx == nil {
		return fmt.Errorf("quote_shipping: checkout context must not be nil")
	}
	if _, ok := cctx.GetMeta(ShippingQuoteMetaKey); ok {
		return nil // idempotent
	}
	if cctx.Cart == nil {
		return fmt.Errorf("quote_shipping: cart not loaded")
	}
	zero, err := shared.Zero(cctx.Currency)
	if err != nil {
		return fmt.Errorf("quote_shipping: %w", err)
	}

	needsShipping, err := shippingRequiredFromMeta(cctx)
	if err != nil {
		return fmt.Errorf("quote_shipping: %w", err)
	}
	if !needsShipping {
		cctx.SetMeta(ShippingQuoteMetaKey, &ShippingQuote{Amount: zero, TaxAmount: zero})
		return nil
	}

	pctx, err := pricingFromMeta(cctx)
	if err != nil {
		return fmt.Errorf("quote_shipping: %w", err)
	}

	subtotal, err := discountedCartSubtotal(pctx)
	if err != nil {
		return fmt.Errorf("quote_shipping: subtotal after discounts: %w", err)
	}
	query := checkoutmethod.QueryFromContext(ctx, cctx.Input.Address.Country, cctx.Currency, &subtotal)
	// Checkout quotes with the cart id because the order does not exist yet.
	req := shipping.QuoteRequest{CartID: cctx.CartID, Currency: cctx.Currency, ItemCount: cctx.Cart.TotalQuantity()}
	req.WeightGrams, req.WeightKnown = cartWeightFromMeta(cctx)
	option, rate, err := s.availability.SelectShipping(ctx, query, cctx.Input.ShippingMethod, req)
	if err != nil {
		return err
	}

	quote := &ShippingQuote{
		Required:  true,
		Method:    option.Code,
		Rate:      rate,
		Amount:    rate.Cost,
		TaxAmount: zero,
	}
	if rate.Cost.IsPositive() {
		bps, err := pricing.MainTaxRateBps(pctx.Items)
		if err != nil {
			return fmt.Errorf("quote_shipping: %w", err)
		}
		quote.TaxRateBps = bps
		if bps > 0 {
			mode := pricingTaxMode(pctx)
			shippingTax, err := tax.Calculate(rate.Cost, tax.TaxRate{Rate: bps}, mode)
			if err != nil {
				return fmt.Errorf("quote_shipping: shipping tax: %w", err)
			}
			quote.TaxAmount = shippingTax
			// PR-1913f: in a tax-inclusive store the configured cost already
			// contains its VAT. The order keeps the net shipping and its VAT,
			// so net + VAT is the cost the shopper was shown.
			if mode == tax.ModeInclusive {
				net, err := rate.Cost.Sub(shippingTax)
				if err != nil {
					return fmt.Errorf("quote_shipping: shipping net: %w", err)
				}
				quote.Amount = net
			}
		}
	}
	if cctx.requiresZeroPayable {
		due, err := pctx.GrandTotal.AddChecked(quote.Amount)
		if err != nil {
			return err
		}
		if !quote.TaxAmount.IsZero() || due.Amount() > cctx.Input.StoreCreditAmount {
			return apperror.Validation(unavailablePayment)
		}
	}
	cctx.SetMeta(ShippingQuoteMetaKey, quote)
	return nil
}

// discountedCartSubtotal is the goods amount method limits compare
// (shipping and payment minimum / maximum, free shipping): the goods after
// discounts as the shopper sees them. With exclusive pricing that is the net
// (Subtotal − DiscountsTotal). With inclusive pricing the tax step took the
// VAT out of the line totals, so the included VAT is added back and the
// limit compares the shelf amount after discounts (PR-1913f).
func discountedCartSubtotal(pctx *pricing.PricingContext) (shared.Money, error) {
	subtotal, err := pctx.Subtotal.Sub(pctx.DiscountsTotal)
	if err != nil {
		return shared.Money{}, err
	}
	included, err := includedTaxTotal(pctx, subtotal.Currency())
	if err != nil {
		return shared.Money{}, err
	}
	subtotal, err = subtotal.AddChecked(included)
	if err != nil {
		return shared.Money{}, err
	}
	if subtotal.IsNegative() {
		return shared.Zero(subtotal.Currency())
	}
	return subtotal, nil
}

// includedTaxTotal sums the tax adjustments marked Included, on lines and
// on the cart. Zero with exclusive pricing.
func includedTaxTotal(pctx *pricing.PricingContext, currency string) (shared.Money, error) {
	total, err := shared.Zero(currency)
	if err != nil {
		return shared.Money{}, err
	}
	add := func(adjs []pricing.Adjustment) error {
		for _, adj := range adjs {
			if adj.Type != pricing.AdjustmentTax || !adj.Included {
				continue
			}
			next, err := total.AddChecked(adj.Amount)
			if err != nil {
				return err
			}
			total = next
		}
		return nil
	}
	for i := range pctx.Items {
		if err := add(pctx.Items[i].Adjustments); err != nil {
			return shared.Money{}, err
		}
	}
	if err := add(pctx.Adjustments); err != nil {
		return shared.Money{}, err
	}
	return total, nil
}

// pricingTaxMode is the tax mode the goods were priced with: inclusive only
// when pricing meta says so, else exclusive (also when no tax applies).
func pricingTaxMode(pctx *pricing.PricingContext) tax.TaxMode {
	if s, ok := pctx.Meta["tax_mode"].(string); ok && tax.TaxMode(s) == tax.ModeInclusive {
		return tax.ModeInclusive
	}
	return tax.ModeExclusive
}

// shippingQuoteFromMeta returns the quote, or nil when quote_shipping has
// not run.
func shippingQuoteFromMeta(cctx *Context) (*ShippingQuote, error) {
	raw, ok := cctx.GetMeta(ShippingQuoteMetaKey)
	if !ok {
		return nil, nil
	}
	quote, ok := raw.(*ShippingQuote)
	if !ok || quote == nil {
		return nil, fmt.Errorf("shipping quote meta has unexpected type %T", raw)
	}
	return quote, nil
}

func pricingFromMeta(cctx *Context) (*pricing.PricingContext, error) {
	raw, ok := cctx.GetMeta("pricing")
	if !ok {
		return nil, fmt.Errorf("pricing context not found in meta")
	}
	pctx, ok := raw.(*pricing.PricingContext)
	if !ok || pctx == nil {
		return nil, fmt.Errorf("invalid pricing context type")
	}
	return pctx, nil
}

// cartWeightFromMeta returns the cart weight ValidateCartStep stored, or an
// unknown weight when it is missing (PR-1992).
func cartWeightFromMeta(cctx *Context) (int64, bool) {
	raw, ok := cctx.GetMeta(CartWeightMetaKey)
	if !ok {
		return 0, false
	}
	w, ok := raw.(catalog.CartWeight)
	if !ok {
		return 0, false
	}
	return w.Grams, !w.Unknown
}
