package checkout

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

const unavailablePayment = "selected payment method is unavailable"

type CheckPaymentMethodStep struct{ availability *checkoutmethod.Availability }

func NewCheckPaymentMethodStep(availability *checkoutmethod.Availability) *CheckPaymentMethodStep {
	if !availability.HasPayments() {
		panic("checkout: registered payment availability is required")
	}
	return &CheckPaymentMethodStep{availability: availability}
}

func (*CheckPaymentMethodStep) Name() string { return "check_payment_method" }

func (s *CheckPaymentMethodStep) Execute(ctx context.Context, cctx *Context) error {
	if cctx == nil {
		return fmt.Errorf("check_payment_method: checkout context is required")
	}
	pctx, err := pricingFromMeta(cctx)
	if err != nil {
		return err
	}
	cctx.paymentOption = nil
	cctx.requiresZeroPayable = false
	total, err := discountedCartSubtotal(pctx)
	if err != nil {
		return err
	}
	options, err := s.availability.Payment(ctx, checkoutmethod.QueryFromContext(ctx, cctx.Input.Address.Country, cctx.Currency, &total))
	if err != nil {
		return err
	}
	for _, option := range options {
		if cctx.Input.PaymentMethod == "" || cctx.Input.PaymentMethod == string(option.Code) {
			cctx.paymentOption = &option
			cctx.Input.PaymentMethod = string(option.Code)
			cctx.SetMeta("checkout_payment_method", cctx.Input.PaymentMethod)
			return nil
		}
	}
	// Store credit cannot cover VAT. Shipping and the actual credit redemption
	// are still pending. The order
	// step verifies its exact payable amount before it saves anything.
	if pctx.TaxTotal.IsZero() && (pctx.GrandTotal.IsZero() || (cctx.CustomerID != "" && cctx.Input.StoreCreditAmount > 0 && cctx.Input.StoreCreditAmount >= pctx.GrandTotal.Amount())) {
		cctx.requiresZeroPayable = true
		return nil
	}
	return apperror.Validation(unavailablePayment)
}
