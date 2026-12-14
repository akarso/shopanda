package pricing_test

import (
	"context"
	"testing"

	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/tax"
)

// netTaxPipeline mirrors the core order: cart promotions → split → tax → finalize.
func netTaxPipeline(promos []promotion.Promotion, rates map[string]*tax.TaxRate) pricing.Pipeline {
	return pricing.NewPipeline(
		appPricing.NewCatalogPromotionStep(&stubPromotionRepo{}, &stubCouponRepo{}, nil),
		appPricing.NewCartPromotionStep(&stubPromotionRepo{promos: promos}, &stubCouponRepo{}, nil),
		pricing.NewCartDiscountSplitStep(),
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(&mockRateRepo{rates: rates}, "standard")),
		pricing.NewFinalizeStep(),
	)
}

func cartPercentPromo(pct int) promotion.Promotion {
	return makeCartPromo("pc", "cart off", true, false,
		map[string]interface{}{"type": "min_cart_total", "value": 1, "currency": "PLN"},
		map[string]interface{}{"type": "percentage", "percentage": pct})
}

func taxAmounts(pctx *pricing.PricingContext) []int64 {
	out := make([]int64, len(pctx.Items))
	for i, item := range pctx.Items {
		for _, adj := range item.Adjustments {
			if adj.Type == pricing.AdjustmentTax {
				out[i] += adj.Amount.Amount()
			}
		}
	}
	return out
}

func sumNet(t *testing.T, pctx *pricing.PricingContext) int64 {
	t.Helper()
	var sum int64
	for _, item := range pctx.Items {
		net, err := item.NetTotal()
		if err != nil {
			t.Fatal(err)
		}
		sum += net.Amount()
	}
	return sum
}

func TestNetTax_CartDiscountLowersVATBase(t *testing.T) {
	rates := map[string]*tax.TaxRate{"PL:standard:": {ID: "r", Country: "PL", Class: "standard", Rate: 2300}}
	pipeline := netTaxPipeline([]promotion.Promotion{cartPercentPromo(10)}, rates)

	item, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(10000, "PLN"))
	pctx := taxPricingContext(t, "PLN", "PL", "exclusive", item)
	if err := pipeline.Execute(context.Background(), &pctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Net 9000 → VAT 2070 (gross base would give 2300).
	if got := taxAmounts(&pctx)[0]; got != 2070 {
		t.Errorf("tax = %d, want 2070", got)
	}
	if pctx.DiscountsTotal.Amount() != 1000 {
		t.Errorf("DiscountsTotal = %d, want 1000", pctx.DiscountsTotal.Amount())
	}
	if pctx.GrandTotal.Amount() != 9000+2070 {
		t.Errorf("GrandTotal = %d, want %d", pctx.GrandTotal.Amount(), 9000+2070)
	}
}

func TestNetTax_MixedRates(t *testing.T) {
	rates := map[string]*tax.TaxRate{
		"PL:standard:": {ID: "r1", Country: "PL", Class: "standard", Rate: 2300},
		"PL:reduced:":  {ID: "r2", Country: "PL", Class: "reduced", Rate: 800},
	}
	pipeline := netTaxPipeline([]promotion.Promotion{cartPercentPromo(10)}, rates)

	a, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(10000, "PLN"))
	b, _ := pricing.NewPricingItem("v2", 1, shared.MustNewMoney(5000, "PLN"))
	pctx := taxPricingContext(t, "PLN", "PL", "exclusive", a, b)
	pctx.Meta["tax_classes"] = map[string]string{"v2": "reduced"}
	if err := pipeline.Execute(context.Background(), &pctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Cart discount 1500 splits 1000/500 → nets 9000/4500.
	if got := []int64{pctx.Items[0].CartDiscount.Amount(), pctx.Items[1].CartDiscount.Amount()}; got[0] != 1000 || got[1] != 500 {
		t.Fatalf("shares = %v, want [1000 500]", got)
	}
	tx := taxAmounts(&pctx)
	if tx[0] != 2070 || tx[1] != 360 {
		t.Errorf("tax = %v, want [2070 360]", tx)
	}
	if pctx.TaxTotal.Amount() != 2430 {
		t.Errorf("TaxTotal = %d, want 2430", pctx.TaxTotal.Amount())
	}
	net := sumNet(t, &pctx)
	if net != 13500 {
		t.Errorf("sum net = %d, want 13500", net)
	}
	if pctx.GrandTotal.Amount() != net+pctx.TaxTotal.Amount() {
		t.Errorf("GrandTotal = %d, want Σnet+tax = %d", pctx.GrandTotal.Amount(), net+pctx.TaxTotal.Amount())
	}
}

func TestNetTax_CartPromotionApplyToLowersOnlyMatchingLines(t *testing.T) {
	// 10% cart promotion on the shoe line only, in a cart with a hat at a
	// reduced rate. The whole 1000 discount lowers the shoe's VAT base.
	rates := map[string]*tax.TaxRate{
		"PL:standard:": {ID: "r1", Country: "PL", Class: "standard", Rate: 2300},
		"PL:reduced:":  {ID: "r2", Country: "PL", Class: "reduced", Rate: 800},
	}
	promo := makeCartPromo("pa", "Shoes 10%", true, false, tree(),
		map[string]interface{}{"type": "percentage", "percentage": 10,
			"apply_to": tree(leaf("product_sku", "eq", "shoe-1"))})
	pipeline := pricing.NewPipeline(
		appPricing.NewCartPromotionStep(&stubPromotionRepo{promos: []promotion.Promotion{promo}}, &stubCouponRepo{}, nil).
			WithCatalogFacts(testFacts().Load),
		pricing.NewCartDiscountSplitStep(),
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(&mockRateRepo{rates: rates}, "standard")),
		pricing.NewFinalizeStep(),
	)

	shoe, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(10000, "PLN"))
	hat, _ := pricing.NewPricingItem("v2", 1, shared.MustNewMoney(5000, "PLN"))
	pctx := taxPricingContext(t, "PLN", "PL", "exclusive", shoe, hat)
	pctx.Meta["tax_classes"] = map[string]string{"v2": "reduced"}
	if err := pipeline.Execute(context.Background(), &pctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if got := []int64{pctx.Items[0].CartDiscount.Amount(), pctx.Items[1].CartDiscount.Amount()}; got[0] != 1000 || got[1] != 0 {
		t.Fatalf("shares = %v, want [1000 0]", got)
	}
	tx := taxAmounts(&pctx)
	if tx[0] != 2070 || tx[1] != 400 {
		t.Errorf("tax = %v, want [2070 400]", tx)
	}
	if pctx.GrandTotal.Amount() != 14000+2470 {
		t.Errorf("GrandTotal = %d, want %d", pctx.GrandTotal.Amount(), 14000+2470)
	}
}

func TestNetTax_LineDiscountLowersVATBase(t *testing.T) {
	rates := map[string]*tax.TaxRate{"DE:standard:": {ID: "r", Country: "DE", Class: "standard", Rate: 1900}}
	step := appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(&mockRateRepo{rates: rates}, "standard"))

	item, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(10000, "EUR"))
	disc, _ := pricing.NewAdjustment(pricing.AdjustmentDiscount, "promo.cat", shared.MustNewMoney(2000, "EUR"))
	item.Adjustments = append(item.Adjustments, disc)
	pctx := taxPricingContext(t, "EUR", "DE", "exclusive", item)
	if err := step.Apply(context.Background(), &pctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// 8000 × 19% = 1520.
	if got := taxAmounts(&pctx)[0]; got != 1520 {
		t.Errorf("tax = %d, want 1520", got)
	}
}

func TestNetTax_InclusiveWithCartDiscount(t *testing.T) {
	rates := map[string]*tax.TaxRate{"PL:standard:": {ID: "r", Country: "PL", Class: "standard", Rate: 2300}}
	pipeline := netTaxPipeline([]promotion.Promotion{cartPercentPromo(10)}, rates)

	// Shelf 12300 incl. VAT; 10% off → pays 11070, of which VAT 2070.
	item, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(12300, "PLN"))
	pctx := taxPricingContext(t, "PLN", "PL", "inclusive", item)
	if err := pipeline.Execute(context.Background(), &pctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := taxAmounts(&pctx)[0]; got != 2070 {
		t.Errorf("tax = %d, want 2070", got)
	}
	if pctx.GrandTotal.Amount() != 11070 {
		t.Errorf("GrandTotal = %d, want 11070", pctx.GrandTotal.Amount())
	}
	if net := sumNet(t, &pctx); net+pctx.TaxTotal.Amount() != pctx.GrandTotal.Amount() {
		t.Errorf("Σnet %d + tax %d != GrandTotal %d", net, pctx.TaxTotal.Amount(), pctx.GrandTotal.Amount())
	}
}

func TestNetTax_FixedDiscountAboveCartIsCapped(t *testing.T) {
	// Existing rule: a fixed cart discount is capped at the cart value by the
	// promotion step; the split then gives every line its full value.
	rates := map[string]*tax.TaxRate{"PL:standard:": {ID: "r", Country: "PL", Class: "standard", Rate: 2300}}
	promo := makeCartPromo("pf", "big fixed", true, false,
		map[string]interface{}{"type": "min_cart_total", "value": 1, "currency": "PLN"},
		map[string]interface{}{"type": "fixed", "amount": 50000, "currency": "PLN"})
	pipeline := netTaxPipeline([]promotion.Promotion{promo}, rates)

	a, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(1000, "PLN"))
	b, _ := pricing.NewPricingItem("v2", 2, shared.MustNewMoney(1500, "PLN"))
	pctx := taxPricingContext(t, "PLN", "PL", "exclusive", a, b)
	if err := pipeline.Execute(context.Background(), &pctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if pctx.DiscountsTotal.Amount() != 4000 {
		t.Errorf("DiscountsTotal = %d, want 4000", pctx.DiscountsTotal.Amount())
	}
	if net := sumNet(t, &pctx); net != 0 {
		t.Errorf("sum net = %d, want 0", net)
	}
	if pctx.TaxTotal.Amount() != 0 || pctx.GrandTotal.Amount() != 0 {
		t.Errorf("tax = %d, grand = %d; want 0, 0", pctx.TaxTotal.Amount(), pctx.GrandTotal.Amount())
	}
}

func TestNetTax_StackedCartDiscountsCappedAtCart(t *testing.T) {
	// Two fixed promotions, each under the cart value, together above it.
	// The promotion step caps the second at the remaining value (PR-1914).
	rates := map[string]*tax.TaxRate{"PL:standard:": {ID: "r", Country: "PL", Class: "standard", Rate: 2300}}
	p1 := makeCartPromo("p1", "700 off", true, false,
		map[string]interface{}{"type": "min_cart_total", "value": 1, "currency": "PLN"},
		map[string]interface{}{"type": "fixed", "amount": 700, "currency": "PLN"})
	p2 := makeCartPromo("p2", "600 off", true, false,
		map[string]interface{}{"type": "min_cart_total", "value": 1, "currency": "PLN"},
		map[string]interface{}{"type": "fixed", "amount": 600, "currency": "PLN"})
	pipeline := netTaxPipeline([]promotion.Promotion{p1, p2}, rates)

	item, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(1000, "PLN"))
	pctx := taxPricingContext(t, "PLN", "PL", "exclusive", item)
	if err := pipeline.Execute(context.Background(), &pctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if pctx.DiscountsTotal.Amount() != 1000 {
		t.Errorf("DiscountsTotal = %d, want 1000", pctx.DiscountsTotal.Amount())
	}
	if pctx.GrandTotal.Amount() != 0 {
		t.Errorf("GrandTotal = %d, want 0", pctx.GrandTotal.Amount())
	}
}
