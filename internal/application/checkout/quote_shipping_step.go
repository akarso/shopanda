package checkout

import (
	"context"
	"fmt"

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
	providers *shipping.ProviderRegistry
}

// NewQuoteShippingStep creates a QuoteShippingStep.
func NewQuoteShippingStep(providers *shipping.ProviderRegistry) *QuoteShippingStep {
	if providers == nil || providers.Len() == 0 {
		panic("checkout: shipping registry must not be empty")
	}
	return &QuoteShippingStep{providers: providers}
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

	provider, err := s.providers.Resolve(cctx.Input.ShippingMethod)
	if err != nil {
		return apperror.Validation("selected shipping method is unavailable")
	}
	// The order does not exist yet: the cart id is the checkout reference,
	// the same one the storefront shipping page quotes with.
	rate, err := provider.CalculateRate(ctx, shipping.QuoteRequest{CartID: cctx.CartID, Currency: cctx.Currency, ItemCount: cctx.Cart.TotalQuantity(), Country: cctx.Input.Address.Country, Subtotal: pctx.Subtotal, Fields: s.providers.DefaultFields(provider.Method())})
	if err != nil {
		return fmt.Errorf("quote_shipping: calculate rate: %w", err)
	}
	if rate.Cost.Currency() != cctx.Currency {
		return fmt.Errorf("quote_shipping: rate currency %q does not match checkout currency %q", rate.Cost.Currency(), cctx.Currency)
	}
	if rate.Cost.IsNegative() {
		return fmt.Errorf("quote_shipping: rate cost must be non-negative")
	}

	quote := &ShippingQuote{
		Required:  true,
		Method:    provider.Method(),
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
