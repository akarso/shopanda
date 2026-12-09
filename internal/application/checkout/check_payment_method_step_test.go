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
	availability := checkoutmethod.NewAvailability(shippingReg, nil, nil).WithPayments(paymentReg)
	check := checkout.NewCheckPaymentMethodStep(availability)
	for _, tc := range []struct {
		name                                     string
		balance, credit, vat                     int64
		coupon, shipping, wantOrder, wantRelease bool
	}{
		{name: "full credit", balance: 2000, credit: 2000, wantOrder: true},
		{name: "insufficient credit releases reservation", balance: 1999, credit: 2000, wantRelease: true},
		{name: "credit cannot cover VAT", balance: 2500, credit: 2500, vat: 500},
		{name: "100 percent coupon", coupon: true, wantOrder: true},
		{name: "100 percent coupon with paid shipping", coupon: true, shipping: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			cctx := checkout.NewContext("cart", "customer", "EUR")
			attachCreateOrderInput(cctx)
			cctx.Cart = cartWithItems037(t, "customer", "v1")
			cctx.Input.StoreCreditAmount = tc.credit
			setShippingRequired047(cctx, tc.shipping)
			pctx := pricingContext037(t, "v1")
			if tc.coupon {
				if err := (cartDiscountStep{line: map[string]int64{"v1": 2000}}).Apply(ctx, pctx); err != nil {
					t.Fatal(err)
				}
			}
			if tc.vat > 0 {
				vat, err := pricing.NewAdjustment(pricing.AdjustmentTax, "VAT", shared.MustNewMoney(tc.vat, "EUR"))
				if err != nil {
					t.Fatal(err)
				}
				pctx.Adjustments = append(pctx.Adjustments, vat)
			}
			if err := pricing.NewFinalizeStep().Apply(ctx, pctx); err != nil {
				t.Fatal(err)
			}
			cctx.SetMeta("pricing", pctx)
			credits := &mockStoreCreditService{balance: tc.balance}
			orders := &mockOrderRepo{}
			payments := &mockPaymentRepo047{}
			reservations := &mockReservationRepo{}
			create := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, credits, nil, idleProducts(), idleComponents(), idlePrices()).
				WithReservations(reservations)
			log := logger.New("error")
			steps := []checkout.Step{check, checkout.NewQuoteShippingStep(availability), newPermissiveReserveStep(reservations), create, checkout.NewCheckedInitiatePaymentStep(payments)}
			err := checkout.NewWorkflow(steps, event.NewBus(log), log).Execute(ctx, cctx)
			if !tc.wantOrder {
				if !apperror.Is(err, apperror.CodeValidation) || orders.saved != nil || len(credits.redeemed) != 0 {
					t.Fatalf("error=%v order=%v redeemed=%v", err, orders.saved, credits.redeemed)
				}
				if tc.wantRelease {
					if len(reservations.reserved) != 1 || len(reservations.released) != 1 || reservations.released[0] != reservations.reserved[0].ID {
						t.Fatalf("reserved=%v released=%v", reservations.reserved, reservations.released)
					}
				} else if len(reservations.reserved) != 0 {
					t.Fatalf("unexpected reservations: %+v", reservations.reserved)
				}
				return
			}
			skipped, _ := cctx.GetMeta("payment_skipped")
			if err != nil || orders.saved == nil || skipped != true || payments.created != nil {
				t.Fatalf("error=%v order=%v skipped=%v payment=%v", err, orders.saved, skipped, payments.created)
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
