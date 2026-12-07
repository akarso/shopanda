package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
)

// PR-1917 (D6): the order stores each line's discount and charges the net.

// cartDiscountStep adds a cart-level discount (percent of the cart value, or
// a fixed amount) and optional catalog discounts on given lines, like the
// promotion steps do.
type cartDiscountStep struct {
	percent int64
	fixed   int64
	line    map[string]int64
}

func (s cartDiscountStep) Name() string { return "test_discounts" }

func (s cartDiscountStep) Apply(_ context.Context, pctx *pricing.PricingContext) error {
	var value int64
	for i := range pctx.Items {
		item := &pctx.Items[i]
		if amt := s.line[item.VariantID]; amt > 0 {
			adj, err := pricing.NewAdjustment(pricing.AdjustmentDiscount, "catalog", shared.MustNewMoney(amt, pctx.Currency))
			if err != nil {
				return err
			}
			item.Adjustments = append(item.Adjustments, adj)
		}
		value += item.Total.Amount()
	}
	amount := s.fixed + value*s.percent/100
	if amount == 0 {
		return nil
	}
	adj, err := pricing.NewAdjustment(pricing.AdjustmentDiscount, "cart", shared.MustNewMoney(amount, pctx.Currency))
	if err != nil {
		return err
	}
	pctx.Adjustments = append(pctx.Adjustments, adj)
	return nil
}

// newDiscountEnv is newShippingChargeEnv with the discount, split, rate-table
// tax (DE 23%) and finalize steps in the pricing pipeline.
func newDiscountEnv(t *testing.T, shippingCost int64, discounts cartDiscountStep, variantIDs ...string) *shippingChargeEnv {
	t.Helper()
	rates := &checkoutTaxRateRepo{rates: map[string]*tax.TaxRate{
		"DE:standard:": {ID: "r-std", Country: "DE", Class: "standard", Rate: 2300},
	}}
	pipeline := pricing.NewPipeline(
		discounts,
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
	cctx.Cart = cartWithItems037(t, "cust-1", variantIDs...) // qty 2 × 1000 each
	cctx.SetMeta("tax_country", "DE")
	cctx.SetMeta("tax_mode", string(tax.ModeExclusive))
	setShippingRequired047(cctx, true)
	env.cctx = cctx
	return env
}

func TestOrderDiscount_CartPercentChargesNet(t *testing.T) {
	env := newDiscountEnv(t, 500, cartDiscountStep{percent: 10}, "v1")
	env.run(t)

	o := env.cctx.Order
	if o.TotalAmount.Amount() != 1800 {
		t.Fatalf("TotalAmount = %d, want 1800 (2000 − 10%%)", o.TotalAmount.Amount())
	}
	if o.DiscountAmount.Amount() != 200 {
		t.Fatalf("DiscountAmount = %d, want 200", o.DiscountAmount.Amount())
	}
	if items := o.Items(); items[0].UnitPrice.Amount() != 1000 || items[0].Discount().Amount() != 200 {
		t.Fatalf("line = unit %d discount %d, want 1000/200", items[0].UnitPrice.Amount(), items[0].Discount().Amount())
	}
	// VAT 23% on net 1800 = 414; shipping 500 + VAT 115.
	if o.TaxAmount.Amount() != 414+115 {
		t.Fatalf("TaxAmount = %d, want 529", o.TaxAmount.Amount())
	}
	if got := payable(t, env); got != 1800+414+500+115 {
		t.Fatalf("payable = %d, want 2829", got)
	}
	if env.payments.created == nil || env.payments.created.Amount.Amount() != 2829 {
		t.Fatalf("charged payment = %+v, want 2829", env.payments.created)
	}
	// The charge equals the pricing grand total plus shipping and its VAT.
	raw, _ := env.cctx.GetMeta("pricing")
	pctx := raw.(*pricing.PricingContext)
	if want := pctx.GrandTotal.Amount() + 500 + 115; payable(t, env) != want {
		t.Fatalf("payable = %d, want pricing grand total + shipping = %d", payable(t, env), want)
	}
	if env.orders.saved == nil || env.orders.saved.Items()[0].Discount().Amount() != 200 {
		t.Fatal("saved order must carry the line discount")
	}
}

func TestOrderDiscount_LineAndCartDiscountsStoredPerLine(t *testing.T) {
	// v1, v2: 2 × 1000 each. Catalog 100 on v1; cart 300 split by value after
	// line discounts (1900 / 2000) → 146 / 154.
	env := newDiscountEnv(t, 0, cartDiscountStep{fixed: 300, line: map[string]int64{"v1": 100}}, "v1", "v2")
	env.run(t)

	o := env.cctx.Order
	items := indexOrderItems(t, o.Items())
	if got := items["v1"].Discount().Amount(); got != 246 {
		t.Fatalf("v1 discount = %d, want 246 (100 + 146)", got)
	}
	if got := items["v2"].Discount().Amount(); got != 154 {
		t.Fatalf("v2 discount = %d, want 154", got)
	}
	if o.DiscountAmount.Amount() != 400 || o.TotalAmount.Amount() != 3600 {
		t.Fatalf("discount=%d total=%d, want 400/3600", o.DiscountAmount.Amount(), o.TotalAmount.Amount())
	}
	sub, err := o.Subtotal()
	if err != nil || sub.Amount() != 4000 {
		t.Fatalf("Subtotal = %d (%v), want 4000", sub.Amount(), err)
	}
}

func TestOrderDiscount_StoreCreditCappedAtNetPlusShipping(t *testing.T) {
	env := newDiscountEnv(t, 500, cartDiscountStep{percent: 10}, "v1")
	env.credits.balance = 100000
	env.cctx.Input.StoreCreditAmount = 100000
	env.run(t)
	o := env.cctx.Order
	if o.StoreCreditApplied.Amount() != 2300 {
		t.Fatalf("credit applied = %d, want 2300 (net 1800 + shipping 500)", o.StoreCreditApplied.Amount())
	}
	if got := payable(t, env); got != 529 {
		t.Fatalf("payable = %d, want 529 (tax stays payable)", got)
	}
}

func TestOrderDiscount_ExplodedBundleSplitsDiscountExactly(t *testing.T) {
	// Leaves: va 300 × 4 = 1200, vb-leaf 400 × 2 = 800. Parent discount 333
	// → 200 / 133 by value (largest remainder), nets 1000 / 667.
	products, variants, components, prices := explodeBundleCatalog(t, true, catalog.PricingModeDynamic, catalog.StockModeDynamic)
	step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices)
	cctx := explodeCheckout(t, "vb", 2, 1000)
	raw, _ := cctx.GetMeta("pricing")
	pctx := raw.(*pricing.PricingContext)
	pctx.Items[0].CartDiscount = shared.MustNewMoney(333, "EUR")

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	items := indexOrderItems(t, cctx.Order.Items())
	if got := items["va"].Discount().Amount(); got != 200 {
		t.Fatalf("va discount = %d, want 200", got)
	}
	if got := items["vb-leaf"].Discount().Amount(); got != 133 {
		t.Fatalf("vb-leaf discount = %d, want 133", got)
	}
	net, err := pctx.Items[0].NetTotal()
	if err != nil {
		t.Fatalf("NetTotal: %v", err)
	}
	if cctx.Order.TotalAmount.Amount() != net.Amount() || net.Amount() != 1667 {
		t.Fatalf("order total = %d, parent net = %d, want 1667", cctx.Order.TotalAmount.Amount(), net.Amount())
	}
	if cctx.Order.DiscountAmount.Amount() != 333 {
		t.Fatalf("DiscountAmount = %d, want 333", cctx.Order.DiscountAmount.Amount())
	}
}
