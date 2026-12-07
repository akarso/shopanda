package checkout

import (
	"context"
	"fmt"
	"slices"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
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

	subtotal, err := pctx.Subtotal.Sub(pctx.DiscountsTotal)
	if err != nil {
		return fmt.Errorf("quote_shipping: subtotal after discounts: %w", err)
	}
	if subtotal.IsNegative() {
		subtotal = zero
	}
	options, err := s.availability.Shipping(ctx, checkoutmethod.QueryFromContext(ctx, cctx.Input.Address.Country, cctx.Currency, &subtotal))
	if err != nil {
		return err
	}
	if len(options) == 0 {
		return apperror.Validation("no shipping method is available for this address")
	}
	option := options[0]
	if code := cctx.Input.ShippingMethod; code != "" {
		index := slices.IndexFunc(options, func(candidate checkoutmethod.ShippingOption) bool { return string(candidate.Code) == code })
		if index < 0 {
			return apperror.Validation("selected shipping method is unavailable")
		}
		option = options[index]
	}
	// Checkout quotes with the cart id because the order does not exist yet.
	rate, err := option.Quote(ctx, shipping.QuoteRequest{CartID: cctx.CartID, Currency: cctx.Currency, ItemCount: cctx.Cart.TotalQuantity()})
	if err != nil {
		return fmt.Errorf("quote_shipping: calculate rate: %w", err)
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
			shippingTax, err := tax.Calculate(rate.Cost, tax.TaxRate{Rate: bps}, tax.ModeExclusive)
			if err != nil {
				return fmt.Errorf("quote_shipping: shipping tax: %w", err)
			}
			quote.TaxAmount = shippingTax
		}
	}
	cctx.SetMeta(ShippingQuoteMetaKey, quote)
	return nil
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
