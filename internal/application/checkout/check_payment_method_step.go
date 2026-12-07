package checkout

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

const PaymentOptionMetaKey = "payment_option"

type CheckPaymentMethodStep struct{ availability *checkoutmethod.Availability }

func NewCheckPaymentMethodStep(availability *checkoutmethod.Availability) *CheckPaymentMethodStep {
	if availability == nil {
		panic("checkout: payment availability is required")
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
			cctx.SetMeta(PaymentOptionMetaKey, option)
			return nil
		}
	}
	return apperror.Validation("selected payment method is unavailable")
}
