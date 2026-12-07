package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/infrastructure/manualpay"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type paymentStepObserver struct{ reached bool }

func (*paymentStepObserver) Name() string { return "reserve_inventory" }
func (s *paymentStepObserver) Execute(context.Context, *checkout.Context) error {
	s.reached = true
	return nil
}

func TestCheckPaymentMethod(t *testing.T) {
	shippingReg := shipping.NewProviderRegistry()
	if err := shippingReg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	paymentReg := payment.NewProviderRegistry()
	if err := paymentReg.Register(manualpay.NewProvider(), manualpay.Schema()); err != nil {
		t.Fatal(err)
	}
	if err := paymentReg.Register(&mockPaymentProvider047{method: payment.MethodStripe}, method.Schema{DefaultEnabled: false, DefaultTitle: "Card"}); err != nil {
		t.Fatal(err)
	}
	check := checkout.NewCheckPaymentMethodStep(checkoutmethod.NewAvailability(shippingReg, nil, nil).WithPayments(paymentReg))
	log := logger.New("error")
	for _, requested := range []string{"stripe", ""} {
		t.Run("requested_"+requested, func(t *testing.T) {
			cctx := checkout.NewContext("cart", "customer", "PLN")
			cctx.Input.PaymentMethod = requested
			cctx.SetMeta("pricing", &pricing.PricingContext{
				Subtotal: shared.MustNewMoney(1000, "PLN"), DiscountsTotal: shared.MustNewMoney(200, "PLN"),
			})
			reserve := &paymentStepObserver{}
			err := checkout.NewWorkflow([]checkout.Step{check, reserve}, event.NewBus(log), log).Execute(context.Background(), cctx)
			if requested != "" {
				if !apperror.Is(err, apperror.CodeValidation) || reserve.reached || cctx.Order != nil {
					t.Fatalf("disabled payment: err=%v reserved=%v order=%v", err, reserve.reached, cctx.Order)
				}
				return
			}
			raw, _ := cctx.GetMeta(checkout.PaymentOptionMetaKey)
			option, ok := raw.(checkoutmethod.PaymentOption)
			if err != nil || !reserve.reached || !ok || option.Code != payment.MethodManual || len(option.Instructions()) != 1 {
				t.Fatalf("default option=%+v err=%v reserved=%v", raw, err, reserve.reached)
			}
		})
	}
}
