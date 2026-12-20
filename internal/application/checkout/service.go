package checkout

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// Service orchestrates the checkout workflow.
type Service struct {
	carts             cart.CartRepository
	status            cart.CheckoutStatusWriter
	workflow          *Workflow
	previewPricing    *RecalculatePricingStep
	previewTaxClasses func(context.Context, *cart.Cart, map[string]interface{}) error
	zones             shipping.ZoneRepository
	taxConfig         tax.ConfigGetter
	log               logger.Logger
}

// NewService creates a checkout application service. status closes the cart
// before the workflow runs (and reopens it when no order was persisted).
func NewService(
	carts cart.CartRepository,
	status cart.CheckoutStatusWriter,
	workflow *Workflow,
	log logger.Logger,
) *Service {
	if carts == nil {
		panic("checkout: carts must not be nil")
	}
	if status == nil {
		panic("checkout: cart status writer must not be nil")
	}
	if workflow == nil {
		panic("checkout: workflow must not be nil")
	}
	if log == nil {
		panic("checkout: logger must not be nil")
	}
	return &Service{
		carts:    carts,
		status:   status,
		workflow: workflow,
		log:      log,
	}
}

// WithShippingZones limits checkout to countries on active shipping zones.
// A nil repository keeps the previous behavior: any 2-letter country code.
func (s *Service) WithShippingZones(zones shipping.ZoneRepository) *Service {
	if s != nil {
		s.zones = zones
	}
	return s
}

// WithTaxConfig reads "Prices include tax" (Settings → Tax, PR-1913g) for
// the pricing tax mode. Nil keeps exclusive pricing.
func (s *Service) WithTaxConfig(cfg tax.ConfigGetter) *Service {
	if s != nil {
		s.taxConfig = cfg
	}
	return s
}

// WithPricingPreview enables read-only subtotal previews using the checkout pricing step.
func (s *Service) WithPricingPreview(pricing *RecalculatePricingStep, taxClasses func(context.Context, *cart.Cart, map[string]interface{}) error) *Service {
	s.previewPricing = pricing
	s.previewTaxClasses = taxClasses
	return s
}

type PricingPreview struct {
	DiscountedSubtotal shared.Money
	GrandTotal         shared.Money
	// Tax display (PR-1913i): whether entered prices include VAT (the tax
	// mode priced with), each line's rate by variant, the VAT per rate and
	// the discounts. Zero values when the preview had no tax country.
	TaxIncluded    bool
	LineRates      map[string]int
	TaxByRate      []pricing.RateTax
	DiscountsTotal shared.Money
}

func (s *Service) PreviewCheckoutSubtotal(ctx context.Context, c *cart.Cart, country string) (*shared.Money, error) {
	preview, err := s.PreviewCheckoutPricing(ctx, c, country)
	if err != nil || preview == nil {
		return nil, err
	}
	return &preview.DiscountedSubtotal, nil
}

// PreviewCheckoutPricing uses checkout's pricing and metadata without running
// stock, cart transition, or order steps.
func (s *Service) PreviewCheckoutPricing(ctx context.Context, c *cart.Cart, country string) (*PricingPreview, error) {
	if s == nil || s.previewPricing == nil {
		return nil, nil
	}
	normalized := ""
	if country != "" {
		var err error
		normalized, err = order.ValidateDestinationCountry(country)
		if err != nil {
			return nil, apperror.Validation("country must be a 2-letter ISO code")
		}
	}
	preview := NewContext(c.ID, c.CustomerID, c.Currency)
	preview.Cart = c
	if err := s.setPricingScope(ctx, preview, normalized); err != nil {
		return nil, err
	}
	if s.previewTaxClasses != nil {
		if err := s.previewTaxClasses(ctx, c, preview.Meta); err != nil {
			if apperror.Is(err, apperror.CodeNotFound) || apperror.Is(err, apperror.CodeValidation) {
				return nil, apperror.Validation("A product in your cart is no longer available. Review your cart before checking out.")
			}
			return nil, err
		}
	}
	if err := s.previewPricing.Execute(ctx, preview); err != nil {
		return nil, err
	}
	priced, err := pricingFromMeta(preview)
	if err != nil {
		return nil, err
	}
	subtotal, err := discountedCartSubtotal(priced)
	if err != nil {
		return nil, err
	}
	out := &PricingPreview{DiscountedSubtotal: subtotal, GrandTotal: priced.GrandTotal, DiscountsTotal: priced.DiscountsTotal}
	if mode, ok := preview.GetMeta("tax_mode"); ok {
		out.TaxIncluded = mode == string(tax.ModeInclusive)
	}
	out.LineRates = make(map[string]int, len(priced.Items))
	for _, item := range priced.Items {
		bps, err := pricing.LineTaxRateBps(item)
		if err != nil {
			return nil, err
		}
		out.LineRates[item.VariantID] = bps
	}
	if out.TaxByRate, err = pricing.TaxByRate(priced); err != nil {
		return nil, err
	}
	return out, nil
}

// setPricingScope sets the tax country, the tax mode from the store's
// "Prices include tax" (PR-1913g) and the store id for pricing.
func (s *Service) setPricingScope(ctx context.Context, cctx *Context, country string) error {
	storeID := ""
	if st := store.FromContext(ctx); st != nil {
		storeID = st.ID
		cctx.SetMeta("store_id", st.ID)
	}
	if country != "" {
		included, err := tax.PricesIncludeTax(ctx, s.taxConfig, storeID)
		if err != nil {
			return fmt.Errorf("checkout: %w", err)
		}
		cctx.SetMeta("tax_country", country)
		cctx.SetMeta("tax_mode", string(tax.ModeFor(included)))
	}
	return nil
}

// StartCheckout loads the cart, validates it, closes it (active →
// checked_out) and runs the checkout workflow. A parallel checkout of the
// same cart loses the close and gets a conflict; a later one sees a
// non-active cart. When the workflow fails before an order is persisted the
// cart is reopened; once an order exists it stays closed.
func (s *Service) StartCheckout(ctx context.Context, cartID, customerID string, input Input) (*Context, error) {
	ctx = checkoutmethod.WithZoneSnapshot(ctx)
	if cartID == "" {
		return nil, apperror.Validation("cart id must not be empty")
	}
	input.ContactEmail = strings.ToLower(strings.TrimSpace(input.ContactEmail))
	input.Address = input.Address.Normalize()
	if input.Address.IsZero() {
		return nil, apperror.Validation("address is required")
	}
	switch {
	case input.Address.FirstName == "":
		return nil, apperror.Validation("first name is required")
	case input.Address.LastName == "":
		return nil, apperror.Validation("last name is required")
	case input.Address.Street == "":
		return nil, apperror.Validation("street is required")
	case input.Address.City == "":
		return nil, apperror.Validation("city is required")
	case input.Address.Postcode == "":
		return nil, apperror.Validation("postcode is required")
	case input.Address.Country == "":
		return nil, apperror.Validation("country is required")
	}

	c, err := s.carts.FindByID(ctx, cartID)
	if err != nil {
		return nil, fmt.Errorf("checkout: find cart: %w", err)
	}
	if c == nil {
		return nil, apperror.NotFound("cart not found")
	}
	if !c.IsActive() {
		return nil, apperror.Validation("cart is not active")
	}
	if c.CustomerID != customerID {
		return nil, apperror.Forbidden("cart does not belong to this customer")
	}
	if customerID == "" {
		if input.ContactEmail == "" {
			return nil, apperror.Validation("contact email is required for guest checkout")
		}
		if _, err := mail.ParseAddress(input.ContactEmail); err != nil {
			return nil, apperror.Validation("contact email is invalid")
		}
	} else if input.ContactEmail != "" {
		if _, err := mail.ParseAddress(input.ContactEmail); err != nil {
			return nil, apperror.Validation("contact email is invalid")
		}
	}
	if c.ItemCount() == 0 {
		return nil, apperror.Validation("cart is empty")
	}

	cctx := NewContext(cartID, customerID, c.Currency)
	cctx.Cart = c
	cctx.Input = input
	cctx.SetMeta("checkout_address", input.Address)
	cctx.SetMeta("checkout_contact_email", input.ContactEmail)
	cctx.SetMeta("checkout_shipping_method", input.ShippingMethod)
	cctx.SetMeta("checkout_payment_method", input.PaymentMethod)

	country, err := order.ValidateDestinationCountry(input.Address.Country)
	if err != nil {
		return nil, apperror.Validation("country must be a 2-letter ISO code")
	}
	if err := s.rejectOutsideSellTo(ctx, country); err != nil {
		return nil, err
	}
	if err := s.setPricingScope(ctx, cctx, country); err != nil {
		return nil, err
	}

	s.log.Info("checkout.started", map[string]interface{}{
		"cart_id":           cartID,
		"customer_id":       customerID,
		"guest":             customerID == "",
		"has_contact_email": input.ContactEmail != "",
		"items":             c.ItemCount(),
	})

	if err := s.closeCart(ctx, c); err != nil {
		return nil, err
	}

	if err := s.runWorkflow(ctx, cctx, c); err != nil {
		return cctx, err
	}

	return cctx, nil
}

// closeCart moves the loaded cart to checked_out with a compare-and-set on
// its version and status, and mirrors the result on the in-memory cart.
func (s *Service) closeCart(ctx context.Context, c *cart.Cart) error {
	newVersion, err := s.status.CloseForCheckout(ctx, c.ID, c.Version)
	if errors.Is(err, cart.ErrCheckoutStatusConflict) {
		return apperror.Conflict("cart was changed or is already being checked out")
	}
	if err != nil {
		return fmt.Errorf("checkout: close cart: %w", err)
	}
	if err := c.Checkout(); err != nil {
		return fmt.Errorf("checkout: close cart: %w", err)
	}
	c.Version = newVersion
	return nil
}

// runWorkflow executes the workflow and reopens the cart when it fails
// (error or panic) before an order was persisted.
func (s *Service) runWorkflow(ctx context.Context, cctx *Context, c *cart.Cart) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.reopenCartIfNoOrder(ctx, cctx, c)
			panic(r)
		}
		if err != nil {
			s.reopenCartIfNoOrder(ctx, cctx, c)
		}
	}()
	return s.workflow.Execute(ctx, cctx)
}

// reopenCartIfNoOrder moves the closed cart c back to active when create_order did
// not persist an order (created_order_id unset). It runs on a context
// detached from request cancellation. A failure is logged, not returned, so
// the workflow error stays the one the caller sees.
func (s *Service) reopenCartIfNoOrder(ctx context.Context, cctx *Context, c *cart.Cart) {
	if orderID := createdOrderIDMeta(cctx); orderID != "" {
		s.log.Info("checkout.cart.kept_closed", map[string]interface{}{
			"cart_id":  cctx.CartID,
			"order_id": orderID,
		})
		return
	}
	reopenCtx, cancel := detachedTimeout(ctx, compensateTimeout)
	defer cancel()
	newVersion, err := s.status.ReopenAfterCheckout(reopenCtx, c.ID, c.Version)
	if err != nil {
		s.log.Error("checkout.cart.reopen_failed", err, map[string]interface{}{
			"cart_id": c.ID,
		})
		return
	}
	if err := c.SetStatusFromDB(cart.CartStatusActive); err == nil {
		c.Version = newVersion
	}
	s.log.Info("checkout.cart.reopened", map[string]interface{}{
		"cart_id": c.ID,
	})
}

// rejectOutsideSellTo refuses a destination that no active shipping zone lists.
// With no zone repository the shop still accepts any ISO country.
func (s *Service) rejectOutsideSellTo(ctx context.Context, country string) error {
	if s == nil || s.zones == nil {
		return nil
	}
	zones, err := checkoutmethod.LoadZones(ctx, s.zones)
	if err != nil {
		return fmt.Errorf("checkout: list shipping zones: %w", err)
	}
	if shipping.SellsTo(zones, country) {
		return nil
	}
	return apperror.Validation("this shop does not sell to that country")
}
