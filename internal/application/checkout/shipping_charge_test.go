package checkout_test

import (
	"context"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
)

// PR-1913 (D7): shipping is charged on the order, with VAT at the main rate.

type shippingChargeEnv struct {
	cctx      *checkout.Context
	steps     []checkout.Step
	orders    *mockOrderRepo
	shipments *mockShipmentRepo047
	payments  *mockPaymentRepo047
	credits   *mockStoreCreditService
}

// newShippingChargeEnv prices the cart with the core rate-table calculator
// (DE: standard 23%, reduced 8%), then runs quote_shipping → create_order →
// select_shipping → initiate_payment. classes maps variant → tax class.
func newShippingChargeEnv(t *testing.T, shippingCost int64, classes map[string]string, variantIDs ...string) *shippingChargeEnv {
	t.Helper()
	rates := &checkoutTaxRateRepo{rates: map[string]*tax.TaxRate{
		"DE:standard:": {ID: "r-std", Country: "DE", Class: "standard", Rate: 2300},
		"DE:reduced:":  {ID: "r-red", Country: "DE", Class: "reduced", Rate: 800},
	}}
	pipeline := pricing.NewPipeline(
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(rates, "standard")),
		pricing.NewFinalizeStep(),
	)
	shipReg := shipping.NewProviderRegistry()
	schema := flatrate.Schema(true)
	schema.Fields[0].Default = int64(shippingCost)
	if err := shipReg.Register(flatrate.NewProvider(), schema); err != nil {
		t.Fatal(err)
	}

	env := &shippingChargeEnv{
		orders:    &mockOrderRepo{},
		shipments: &mockShipmentRepo047{},
		payments:  &mockPaymentRepo047{},
		credits:   &mockStoreCreditService{},
	}
	env.steps = []checkout.Step{
		checkout.NewRecalculatePricingStep(pipeline),
		checkout.NewQuoteShippingStep(checkoutmethod.NewAvailability(shipReg, nil, nil)),
		checkout.NewCreateOrderStep(env.orders, &mockVariantRepo037{variants: variantMap037(variantIDs...)}, env.credits, nil, idleProducts(), idleComponents(), idlePrices()),
		checkout.NewSelectShippingStep(shipReg, env.shipments),
		checkout.NewInitiatePaymentStep(paymentRegistryWith(&mockPaymentProvider047{
			method: payment.MethodManual,
			result: payment.ProviderResult{Pending: true, ProviderRef: "manual-ref"},
		}), env.payments),
	}

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	attachCreateOrderInput(cctx)
	cctx.Cart = cartWithItems037(t, "cust-1", variantIDs...) // qty 2 × 1000 each
	cctx.SetMeta("tax_country", "DE")
	cctx.SetMeta("tax_mode", string(tax.ModeExclusive))
	if classes != nil {
		cctx.SetMeta("tax_classes", classes)
	}
	setShippingRequired047(cctx, true)
	env.cctx = cctx
	return env
}

func (e *shippingChargeEnv) run(t *testing.T) {
	t.Helper()
	for _, step := range e.steps {
		if err := step.Execute(context.Background(), e.cctx); err != nil {
			t.Fatalf("%s: %v", step.Name(), err)
		}
	}
}

func payable(t *testing.T, e *shippingChargeEnv) int64 {
	t.Helper()
	p, err := e.cctx.Order.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	return p.Amount()
}

func TestShippingCharge_FlatRateAt23Percent(t *testing.T) {
	env := newShippingChargeEnv(t, 500, nil, "v1", "v2")
	env.run(t)

	o := env.cctx.Order
	// goods 4000, goods VAT 920, shipping 500, shipping VAT 115.
	if o.TotalAmount.Amount() != 4000 || o.ShippingAmount.Amount() != 500 || o.ShippingTaxAmount.Amount() != 115 {
		t.Fatalf("total=%d shipping=%d shipping_tax=%d, want 4000/500/115", o.TotalAmount.Amount(), o.ShippingAmount.Amount(), o.ShippingTaxAmount.Amount())
	}
	if o.TaxAmount.Amount() != 920+115 {
		t.Fatalf("TaxAmount = %d, want 1035 (goods + shipping VAT)", o.TaxAmount.Amount())
	}
	if got := payable(t, env); got != 4000+920+500+115 {
		t.Fatalf("payable = %d, want 5535", got)
	}
	if env.payments.created == nil || env.payments.created.Amount.Amount() != 5535 {
		t.Fatalf("charged payment = %+v, want 5535", env.payments.created)
	}
	if env.shipments.created == nil || env.shipments.created.Cost.Amount() != 500 {
		t.Fatalf("shipment = %+v, want cost 500", env.shipments.created)
	}
	if env.orders.saved == nil || env.orders.saved.ShippingAmount.Amount() != 500 {
		t.Fatal("saved order must carry the shipping amount")
	}
}

func TestShippingCharge_MixedRatesUseMainRate(t *testing.T) {
	// v1 2000 at 23%, v2 3000 at 8% → main rate 8% (higher net value).
	env := newShippingChargeEnv(t, 500, map[string]string{"v1": "standard", "v2": "reduced"}, "v1", "v2")
	env.cctx.Cart.Items[1].UnitPrice = shared.MustNewMoney(1500, "EUR")
	env.run(t)

	o := env.cctx.Order
	if o.ShippingTaxAmount.Amount() != 40 {
		t.Fatalf("shipping tax = %d, want 40 (500 at 8%%)", o.ShippingTaxAmount.Amount())
	}
	// goods VAT: 2000×23% = 460, 3000×8% = 240.
	if o.TaxAmount.Amount() != 460+240+40 {
		t.Fatalf("TaxAmount = %d, want 740", o.TaxAmount.Amount())
	}
	if got := payable(t, env); got != 5000+700+500+40 {
		t.Fatalf("payable = %d, want 6240", got)
	}
	raw, _ := env.cctx.GetMeta(checkout.ShippingQuoteMetaKey)
	if q := raw.(*checkout.ShippingQuote); q.TaxRateBps != 800 {
		t.Fatalf("quote rate = %d, want 800", q.TaxRateBps)
	}
}

func TestShippingCharge_MainRateTieGoesToHigherRate(t *testing.T) {
	env := newShippingChargeEnv(t, 500, map[string]string{"v1": "standard", "v2": "reduced"}, "v1", "v2")
	env.run(t)
	if got := env.cctx.Order.ShippingTaxAmount.Amount(); got != 115 {
		t.Fatalf("shipping tax = %d, want 115 (tie → 23%%)", got)
	}
}

func TestShippingCharge_ZeroShippingAddsNothing(t *testing.T) {
	env := newShippingChargeEnv(t, 0, nil, "v1", "v2")
	env.run(t)
	o := env.cctx.Order
	if !o.ShippingAmount.IsZero() || !o.ShippingTaxAmount.IsZero() {
		t.Fatalf("shipping=%d tax=%d, want 0/0", o.ShippingAmount.Amount(), o.ShippingTaxAmount.Amount())
	}
	if o.TaxAmount.Amount() != 920 {
		t.Fatalf("TaxAmount = %d, want 920", o.TaxAmount.Amount())
	}
	if got := payable(t, env); got != 4920 {
		t.Fatalf("payable = %d, want 4920", got)
	}
}

func TestShippingCharge_NothingToShipChargesNoShipping(t *testing.T) {
	env := newShippingChargeEnv(t, 500, nil, "v1")
	setShippingRequired047(env.cctx, false)
	env.run(t)
	if !env.cctx.Order.ShippingAmount.IsZero() {
		t.Fatalf("shipping = %d, want 0 for a cart with nothing to ship", env.cctx.Order.ShippingAmount.Amount())
	}
	if env.shipments.created != nil {
		t.Fatal("no shipment expected")
	}
	if got := payable(t, env); got != 2000+460 {
		t.Fatalf("payable = %d, want 2460", got)
	}
}

func TestShippingCharge_StoreCreditCoversShipping(t *testing.T) {
	env := newShippingChargeEnv(t, 500, nil, "v1", "v2")
	env.credits.balance = 100000
	env.cctx.Input.StoreCreditAmount = 100000
	env.run(t)
	o := env.cctx.Order
	if o.StoreCreditApplied.Amount() != 4500 {
		t.Fatalf("credit applied = %d, want 4500 (goods + shipping)", o.StoreCreditApplied.Amount())
	}
	if got := payable(t, env); got != 1035 {
		t.Fatalf("payable = %d, want 1035 (tax stays payable)", got)
	}
}

func TestCreateOrder_ShippingRequiredWithoutQuoteFails(t *testing.T) {
	step := checkout.NewCreateOrderStep(&mockOrderRepo{}, &mockVariantRepo037{variants: variantMap037("v1")}, nil, nil, idleProducts(), idleComponents(), idlePrices())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	attachCreateOrderInput(cctx)
	cctx.Cart = cartWithItems037(t, "cust-1", "v1")
	cctx.SetMeta("pricing", pricingContext037(t, "v1"))
	setShippingRequired047(cctx, true)

	err := step.Execute(context.Background(), cctx)
	if err == nil || !strings.Contains(err.Error(), "shipping not quoted") {
		t.Fatalf("err = %v, want shipping not quoted", err)
	}
}

func TestQuoteShipping_UnavailableMethodFailsBeforeOrder(t *testing.T) {
	env := newShippingChargeEnv(t, 500, nil, "v1")
	env.cctx.Input.ShippingMethod = "pickup"
	if err := env.steps[0].Execute(context.Background(), env.cctx); err != nil {
		t.Fatalf("pricing: %v", err)
	}
	if err := env.steps[1].Execute(context.Background(), env.cctx); err == nil {
		t.Fatal("expected unavailable method error from quote_shipping")
	}
	if env.orders.saved != nil {
		t.Fatal("no order may be created")
	}
}
