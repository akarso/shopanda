package checkout_test

import (
	"context"
	"fmt"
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
				Subtotal: shared.MustNewMoney(1000, "PLN"), DiscountsTotal: shared.MustNewMoney(200, "PLN"), GrandTotal: shared.MustNewMoney(800, "PLN"),
			})
			reserve := &paymentStepObserver{}
			err := checkout.NewWorkflow([]checkout.Step{check, reserve}, event.NewBus(log), log).Execute(context.Background(), cctx)
			if requested != "" {
				if !apperror.Is(err, apperror.CodeValidation) || reserve.reached || cctx.Order != nil {
					t.Fatalf("disabled payment: err=%v reserved=%v order=%v", err, reserve.reached, cctx.Order)
				}
				return
			}
			raw, _ := cctx.GetMeta("checkout_payment_method")
			if err != nil || !reserve.reached || raw != "manual" || cctx.Input.PaymentMethod != "manual" {
				t.Fatalf("default option=%+v err=%v reserved=%v", raw, err, reserve.reached)
			}
		})
	}
}

func TestCheckoutWithoutEligiblePaymentAllowsOnlyZeroPayable(t *testing.T) {
	shippingReg := shipping.NewProviderRegistry()
	if err := shippingReg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	paymentReg := payment.NewProviderRegistry()
	if err := paymentReg.Register(manualpay.NewProvider(), method.Schema{DefaultEnabled: false}); err != nil {
		t.Fatal(err)
	}
	check := checkout.NewCheckPaymentMethodStep(checkoutmethod.NewAvailability(shippingReg, nil, nil).WithPayments(paymentReg))
	for _, balance := range []int64{2000, 1999} {
		t.Run(fmt.Sprint(balance), func(t *testing.T) {
			ctx := context.Background()
			cctx := checkout.NewContext("cart", "customer", "EUR")
			attachCreateOrderInput(cctx)
			cctx.Cart = cartWithItems037(t, "customer", "v1")
			cctx.Input.StoreCreditAmount = 2000
			pctx := pricingContext037(t, "v1")
			if err := pricing.NewFinalizeStep().Apply(ctx, pctx); err != nil {
				t.Fatal(err)
			}
			cctx.SetMeta("pricing", pctx)
			credits := &mockStoreCreditService{balance: balance}
			orders := &mockOrderRepo{}
			payments := &mockPaymentRepo047{}
			create := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, credits, nil, idleProducts(), idleComponents(), idlePrices())
			initiate := checkout.NewCheckedInitiatePaymentStep(payments)
			log := logger.New("error")
			err := checkout.NewWorkflow([]checkout.Step{check, create, initiate}, event.NewBus(log), log).Execute(ctx, cctx)
			if balance == 1999 {
				if !apperror.Is(err, apperror.CodeValidation) || orders.saved != nil || len(credits.redeemed) != 0 {
					t.Fatalf("insufficient credit: error=%v order=%v redeemed=%v", err, orders.saved, credits.redeemed)
				}
				return
			}
			skipped, _ := cctx.GetMeta("payment_skipped")
			if err != nil || orders.saved == nil || skipped != true || payments.created != nil {
				t.Fatalf("full credit: error=%v order=%v skipped=%v payment=%v", err, orders.saved, skipped, payments.created)
			}
		})
	}
}

func TestInitiatePaymentRequiresCheckedMethod(t *testing.T) {
	cctx := checkout.NewContext("cart", "customer", "EUR")
	cctx.Order = orderForCheckout047(t)
	cctx.Input.PaymentMethod = "manual"
	cctx.SetMeta("payment_option", "plugin data")
	payments := &mockPaymentRepo047{}
	step := checkout.NewCheckedInitiatePaymentStep(payments)
	if err := step.Execute(context.Background(), cctx); err == nil || payments.created != nil {
		t.Fatalf("unchecked method: error=%v payment=%v", err, payments.created)
	}
}
