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
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

// PR-1927 (F36): fee adjustments from plugin pricing steps reach the order
// and the charge.

// pluginFeeStep is a public (extapi) pricing step, as a plugin writes it: a
// cart-level fee and optional fees on given lines.
type pluginFeeStep struct {
	cart int64
	line map[string]int64
}

func (s pluginFeeStep) Name() string { return "test_plugin_fee" }

func (s pluginFeeStep) Apply(_ context.Context, pctx extapi.PricingContext) error {
	for i, line := range pctx.Items() {
		if amt := s.line[line.VariantID]; amt != 0 {
			if err := pctx.AddItemAdjustment(i, extapi.PricingAdjustment{
				Type:   extapi.AdjustmentFee,
				Code:   "plugin.line_fee",
				Amount: extapi.MustNewMoney(amt, pctx.Currency()),
			}); err != nil {
				return err
			}
		}
	}
	if s.cart == 0 {
		return nil
	}
	return pctx.AddAdjustment(extapi.PricingAdjustment{
		Type:   extapi.AdjustmentFee,
		Code:   "plugin.handling",
		Amount: extapi.MustNewMoney(s.cart, pctx.Currency()),
	})
}

// newFeeEnv runs the plugin fee step (at the default plugin position, before
// tax), the split, rate-table tax (DE 23%) and finalize, then quote_shipping
// → create_order → select_shipping → initiate_payment. Cart: 2 × 1000 per
// variant.
func newFeeEnv(t *testing.T, shippingCost int64, fees pluginFeeStep, variantIDs ...string) *shippingChargeEnv {
	t.Helper()
	rates := &checkoutTaxRateRepo{rates: map[string]*tax.TaxRate{
		"DE:standard:": {ID: "r-std", Country: "DE", Class: "standard", Rate: 2300},
	}}
	pipeline := pricing.NewPipeline(
		pluginsdk.AdaptPricingStep(fees),
		pricing.NewCartDiscountSplitStep(),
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
	cctx.Cart = cartWithItems037(t, "cust-1", variantIDs...)
	cctx.SetMeta("tax_country", "DE")
	cctx.SetMeta("tax_mode", string(tax.ModeExclusive))
	setShippingRequired047(cctx, true)
	env.cctx = cctx
	return env
}

func TestOrderFee_PluginFeeIsCharged(t *testing.T) {
	env := newFeeEnv(t, 500, pluginFeeStep{cart: 300}, "v1")
	env.run(t)

	o := env.cctx.Order
	if o.FeeAmount.Amount() != 300 {
		t.Fatalf("FeeAmount = %d, want 300", o.FeeAmount.Amount())
	}
	// Fees are not taxed: VAT 23% on goods 2000 = 460, shipping VAT 115.
	if o.TaxAmount.Amount() != 460+115 {
		t.Fatalf("TaxAmount = %d, want 575 (fee untaxed)", o.TaxAmount.Amount())
	}
	want := int64(2000 + 460 + 500 + 115 + 300)
	if got := payable(t, env); got != want {
		t.Fatalf("payable = %d, want %d", got, want)
	}
	if env.payments.created == nil || env.payments.created.Amount.Amount() != want {
		t.Fatalf("charged payment = %+v, want %d", env.payments.created, want)
	}
	// The charge equals the pricing grand total (which includes the fee)
	// plus shipping and its VAT.
	raw, _ := env.cctx.GetMeta("pricing")
	pctx := raw.(*pricing.PricingContext)
	if pctx.FeesTotal.Amount() != 300 {
		t.Fatalf("pricing FeesTotal = %d, want 300", pctx.FeesTotal.Amount())
	}
	if w := pctx.GrandTotal.Amount() + 500 + 115; payable(t, env) != w {
		t.Fatalf("payable = %d, want pricing grand total + shipping = %d", payable(t, env), w)
	}
	if env.orders.saved == nil || env.orders.saved.FeeAmount.Amount() != 300 {
		t.Fatal("saved order must carry the fee")
	}
}

func TestOrderFee_LineAndCartFeesSum(t *testing.T) {
	env := newFeeEnv(t, 0, pluginFeeStep{cart: 200, line: map[string]int64{"v1": 100}}, "v1", "v2")
	env.run(t)

	o := env.cctx.Order
	if o.FeeAmount.Amount() != 300 {
		t.Fatalf("FeeAmount = %d, want 300 (line 100 + cart 200)", o.FeeAmount.Amount())
	}
	// Line fees do not change the goods lines.
	if o.TotalAmount.Amount() != 4000 || o.DiscountAmount.Amount() != 0 {
		t.Fatalf("goods total=%d discount=%d, want 4000/0", o.TotalAmount.Amount(), o.DiscountAmount.Amount())
	}
	if got := payable(t, env); got != 4000+920+300 {
		t.Fatalf("payable = %d, want 5220", got)
	}
}

func TestOrderFee_NoFeeChangesNothing(t *testing.T) {
	env := newFeeEnv(t, 500, pluginFeeStep{}, "v1")
	env.run(t)

	o := env.cctx.Order
	if !o.FeeAmount.IsZero() || o.FeeAmount.Currency() != "EUR" {
		t.Fatalf("FeeAmount = %v, want EUR 0", o.FeeAmount)
	}
	if got := payable(t, env); got != 2000+460+500+115 {
		t.Fatalf("payable = %d, want 3075", got)
	}
}

func TestOrderFee_StoreCreditMayCoverFee(t *testing.T) {
	env := newFeeEnv(t, 500, pluginFeeStep{cart: 300}, "v1")
	env.credits.balance = 100000
	env.cctx.Input.StoreCreditAmount = 100000
	env.run(t)

	o := env.cctx.Order
	if o.StoreCreditApplied.Amount() != 2800 {
		t.Fatalf("credit applied = %d, want 2800 (goods 2000 + shipping 500 + fee 300)", o.StoreCreditApplied.Amount())
	}
	if got := payable(t, env); got != 575 {
		t.Fatalf("payable = %d, want 575 (tax stays payable)", got)
	}
}

func TestOrderFee_NegativeFeeTotalFails(t *testing.T) {
	env := newFeeEnv(t, 0, pluginFeeStep{cart: -50}, "v1")
	var err error
	for _, step := range env.steps {
		if err = step.Execute(context.Background(), env.cctx); err != nil {
			break
		}
	}
	if err == nil || !strings.Contains(err.Error(), "fee total") {
		t.Fatalf("err = %v, want negative fee total error", err)
	}
	if env.orders.saved != nil {
		t.Fatal("no order must be saved with a negative fee")
	}
}
