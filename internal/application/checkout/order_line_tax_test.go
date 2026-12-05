package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1926 (D9): each order line stores the VAT charged on it, so a return can
// refund it.

func addLineTax(t *testing.T, pi *pricing.PricingItem, amount int64) {
	t.Helper()
	adj, err := pricing.NewAdjustment(pricing.AdjustmentTax, "tax.DE.standard", shared.MustNewMoney(amount, "EUR"))
	if err != nil {
		t.Fatalf("NewAdjustment: %v", err)
	}
	pi.Adjustments = append(pi.Adjustments, adj)
}

func TestOrderLineTax_StoredFromPricingTaxAdjustments(t *testing.T) {
	// v1, v2: 2 × 1000 each; catalog 100 on v1, cart 300 → nets 1754 / 1846;
	// VAT 23% half-up → 403 / 425; shipping 500 + VAT 115.
	env := newDiscountEnv(t, 500, cartDiscountStep{fixed: 300, line: map[string]int64{"v1": 100}}, "v1", "v2")
	env.run(t)

	o := env.cctx.Order
	items := indexOrderItems(t, o.Items())
	if got := items["v1"].Tax().Amount(); got != 403 {
		t.Fatalf("v1 tax = %d, want 403", got)
	}
	if got := items["v2"].Tax().Amount(); got != 425 {
		t.Fatalf("v2 tax = %d, want 425", got)
	}
	// Line VAT sums to the goods VAT: order tax minus shipping tax.
	if goods := o.TaxAmount.Amount() - o.ShippingTaxAmount.Amount(); goods != 403+425 {
		t.Fatalf("goods tax = %d, want 828 (sum of line VAT)", goods)
	}
	saved := indexOrderItems(t, env.orders.saved.Items())
	if saved["v1"].Tax().Amount() != 403 || saved["v2"].Tax().Amount() != 425 {
		t.Fatal("saved order must carry the line VAT")
	}
}

func TestOrderLineTax_ExplodedBundleSplitsParentTaxByNet(t *testing.T) {
	// Leaves va 1200 / vb-leaf 800 gross; parent discount 333 → nets
	// 1000 / 667. Parent VAT 383 → 229.75 / 153.25 → 230 / 153 (largest
	// remainder), summing to 383.
	products, variants, components, prices := explodeBundleCatalog(t, true, catalog.PricingModeDynamic, catalog.StockModeDynamic)
	step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices)
	cctx := explodeCheckout(t, "vb", 2, 1000)
	raw, _ := cctx.GetMeta("pricing")
	pctx := raw.(*pricing.PricingContext)
	pctx.Items[0].CartDiscount = shared.MustNewMoney(333, "EUR")
	addLineTax(t, &pctx.Items[0], 383)
	pctx.TaxTotal = shared.MustNewMoney(383, "EUR")

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	items := indexOrderItems(t, cctx.Order.Items())
	if got := items["va"].Tax().Amount(); got != 230 {
		t.Fatalf("va tax = %d, want 230", got)
	}
	if got := items["vb-leaf"].Tax().Amount(); got != 153 {
		t.Fatalf("vb-leaf tax = %d, want 153", got)
	}
	if sum := items["va"].Tax().Amount() + items["vb-leaf"].Tax().Amount(); sum != cctx.Order.TaxAmount.Amount() {
		t.Fatalf("line tax sum = %d, want order tax %d", sum, cctx.Order.TaxAmount.Amount())
	}
}

func TestOrderLineTax_MergedVariantSumsTax(t *testing.T) {
	// Standalone va (1 × 300, VAT 69) + bundle b1 × 2 (va 600 + vb-leaf 800,
	// VAT 322 → 138 / 184) + bundle b2 × 1 (va 600, VAT 138).
	// Merged va VAT = 69 + 138 + 138 = 345; vb-leaf 184.
	leafA := explodeProduct("leaf-a", catalog.TypeSimple, catalog.PricingModeFixed, catalog.StockModeFixed, false)
	leafB := explodeProduct("leaf-b", catalog.TypeVirtual, catalog.PricingModeFixed, catalog.StockModeFixed, false)
	bundle1 := explodeProduct("bundle-1", catalog.TypeBundle, catalog.PricingModeDynamic, catalog.StockModeDynamic, true)
	bundle2 := explodeProduct("bundle-2", catalog.TypeBundle, catalog.PricingModeDynamic, catalog.StockModeDynamic, true)
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"leaf-a": leafA, "leaf-b": leafB, "bundle-1": bundle1, "bundle-2": bundle2,
	}}
	variants := &mockVariantRepo037{variants: map[string]*catalog.Variant{
		"va":      explodeVariant(t, "va", "leaf-a", "Leaf A"),
		"vb-leaf": explodeVariant(t, "vb-leaf", "leaf-b", "Leaf B"),
		"b1":      explodeVariant(t, "b1", "bundle-1", "Bundle 1"),
		"b2":      explodeVariant(t, "b2", "bundle-2", "Bundle 2"),
	}}
	components := explodeComponentRepo{rows: []catalog.BundleComponent{
		mustComponent(t, "bundle-1", "leaf-a", 1),
		mustComponent(t, "bundle-1", "leaf-b", 1),
		mustComponent(t, "bundle-2", "leaf-a", 2),
	}}
	prices := explodePriceRepo{byVariant: map[string]int64{"va": 300, "vb-leaf": 400}}
	step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices)

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	attachCreateOrderInput(cctx)
	cart := mustExplodeCart(t)
	pctx, err := pricing.NewPricingContext("EUR")
	if err != nil {
		t.Fatalf("NewPricingContext: %v", err)
	}
	for _, spec := range []struct {
		id  string
		qty int
		amt int64
		tax int64
	}{
		{"va", 1, 300, 69},
		{"b1", 2, 700, 322},
		{"b2", 1, 600, 138},
	} {
		if err := cart.AddItem(spec.id, spec.qty, shared.MustNewMoney(spec.amt, "EUR")); err != nil {
			t.Fatalf("AddItem %s: %v", spec.id, err)
		}
		pi, err := pricing.NewPricingItem(spec.id, spec.qty, shared.MustNewMoney(spec.amt, "EUR"))
		if err != nil {
			t.Fatalf("NewPricingItem: %v", err)
		}
		addLineTax(t, &pi, spec.tax)
		pctx.Items = append(pctx.Items, pi)
	}
	pctx.TaxTotal = shared.MustNewMoney(69+322+138, "EUR")
	cctx.Cart = &cart
	cctx.SetMeta("pricing", &pctx)

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	items := indexOrderItems(t, cctx.Order.Items())
	if got := items["va"].Tax().Amount(); got != 345 {
		t.Fatalf("merged va tax = %d, want 345", got)
	}
	if got := items["vb-leaf"].Tax().Amount(); got != 184 {
		t.Fatalf("vb-leaf tax = %d, want 184", got)
	}
}
