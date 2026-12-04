package pricing_test

import (
	"context"
	"testing"

	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	domain "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1914 (F21): stacked promotions are computed on the remaining value and
// never take more than the line or the cart is worth.

func always() map[string]string { return map[string]string{"type": "always"} }

func pct(p int) map[string]interface{} {
	return map[string]interface{}{"type": "percentage", "percentage": p}
}

func fixed(amount int64, currency string) map[string]interface{} {
	return map[string]interface{}{"type": "fixed", "amount": amount, "currency": currency}
}

func minCart(value int, currency string) map[string]interface{} {
	return map[string]interface{}{"type": "min_cart_total", "value": value, "currency": currency}
}

func lineDiscounts(item domain.PricingItem) []int64 {
	var out []int64
	for _, adj := range item.Adjustments {
		if adj.Type == domain.AdjustmentDiscount {
			out = append(out, adj.Amount.Amount())
		}
	}
	return out
}

func cartDiscounts(pctx *domain.PricingContext) []int64 {
	var out []int64
	for _, adj := range pctx.Adjustments {
		if adj.Type == domain.AdjustmentDiscount {
			out = append(out, adj.Amount.Amount())
		}
	}
	return out
}

func equalInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// promoPipeline runs catalog + cart promotions, the split and finalize.
func promoPipeline(promos []promotion.Promotion, reg *promotion.EvaluatorRegistry) domain.Pipeline {
	repo := &stubPromotionRepo{promos: promos}
	return domain.NewPipeline(
		appPricing.NewCatalogPromotionStep(repo, &stubCouponRepo{}, reg),
		appPricing.NewCartPromotionStep(repo, &stubCouponRepo{}, reg),
		domain.NewCartDiscountSplitStep(),
		domain.NewFinalizeStep(),
	)
}

func TestStacking_CatalogPercentagesCompound(t *testing.T) {
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makePromo("a", "60% A", true, false, always(), pct(60)),
		makePromo("b", "60% B", true, false, always(), pct(60)),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := lineDiscounts(pctx.Items[0]); !equalInts(got, []int64{600, 240}) {
		t.Fatalf("line discounts = %v, want [600 240]", got)
	}
	net, _ := pctx.Items[0].NetTotal()
	if net.Amount() != 160 {
		t.Errorf("net = %d, want 160", net.Amount())
	}
	if pctx.DiscountsTotal.Amount() != 840 || pctx.GrandTotal.Amount() != 160 {
		t.Errorf("discounts = %d, grand = %d; want 840, 160", pctx.DiscountsTotal.Amount(), pctx.GrandTotal.Amount())
	}
}

func TestStacking_CatalogFixedCappedAtRemaining(t *testing.T) {
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makePromo("a", "700 off A", true, false, always(), fixed(700, "EUR")),
		makePromo("b", "700 off B", true, false, always(), fixed(700, "EUR")),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := lineDiscounts(pctx.Items[0]); !equalInts(got, []int64{700, 300}) {
		t.Fatalf("line discounts = %v, want [700 300]", got)
	}
	if pctx.DiscountsTotal.Amount() != 1000 || pctx.GrandTotal.Amount() != 0 {
		t.Errorf("discounts = %d, grand = %d; want 1000, 0", pctx.DiscountsTotal.Amount(), pctx.GrandTotal.Amount())
	}
}

func TestStacking_CatalogThirdPromotionOnEmptyLineSkipped(t *testing.T) {
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makePromo("a", "100%", true, false, always(), pct(100)),
		makePromo("b", "bogo", true, false, always(), map[string]interface{}{"type": "buy_x_get_y", "buy_qty": 1, "get_qty": 1}),
		makePromo("c", "10%", true, false, always(), pct(10)),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := lineDiscounts(pctx.Items[0]); !equalInts(got, []int64{1000}) {
		t.Fatalf("line discounts = %v, want [1000]", got)
	}
}

func TestStacking_CatalogBuyXGetYCappedAtRemaining(t *testing.T) {
	// 4 × 250 = 1000; 50% leaves 500; buy 1 get 1 frees 2 × 250 = 500 → capped at 500.
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 4, 250, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makePromo("a", "50%", true, false, always(), pct(50)),
		makePromo("b", "bogo", true, false, always(), map[string]interface{}{"type": "buy_x_get_y", "buy_qty": 1, "get_qty": 1}),
		makePromo("c", "fixed", true, false, always(), fixed(1, "EUR")),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := lineDiscounts(pctx.Items[0]); !equalInts(got, []int64{500, 500}) {
		t.Fatalf("line discounts = %v, want [500 500]", got)
	}
}

func TestStacking_CatalogPluginActionCappedAtRemaining(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	err := reg.RegisterCatalogAction("everything", "test", func(_ context.Context, _ []byte, item *domain.PricingItem, currency string) (shared.Money, error) {
		return shared.NewMoney(item.Total.Amount()*2, currency)
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err = promoPipeline([]promotion.Promotion{
		makePromo("a", "30%", true, false, always(), pct(30)),
		makePromo("b", "plugin", true, false, always(), map[string]string{"type": "everything"}),
	}, reg).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := lineDiscounts(pctx.Items[0]); !equalInts(got, []int64{300, 700}) {
		t.Fatalf("line discounts = %v, want [300 700]", got)
	}
}

func TestStacking_CartFixedCappedAtRemaining(t *testing.T) {
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makeCartPromo("a", "700 off A", true, false, minCart(1, "EUR"), fixed(700, "EUR")),
		makeCartPromo("b", "700 off B", true, false, minCart(1, "EUR"), fixed(700, "EUR")),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := cartDiscounts(pctx); !equalInts(got, []int64{700, 300}) {
		t.Fatalf("cart discounts = %v, want [700 300]", got)
	}
	if pctx.DiscountsTotal.Amount() != 1000 || pctx.GrandTotal.Amount() != 0 {
		t.Errorf("discounts = %d, grand = %d; want 1000, 0", pctx.DiscountsTotal.Amount(), pctx.GrandTotal.Amount())
	}
}

func TestStacking_CartStepAloneRecordsCappedAmounts(t *testing.T) {
	// Without the split step: the promotion step itself records 700 + 300.
	repo := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("a", "700 off A", true, false, minCart(1, "EUR"), fixed(700, "EUR")),
		makeCartPromo("b", "700 off B", true, false, minCart(1, "EUR"), fixed(700, "EUR")),
	}}
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	if err := appPricing.NewCartPromotionStep(repo, &stubCouponRepo{}, nil).Apply(context.Background(), pctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := cartDiscounts(pctx); !equalInts(got, []int64{700, 300}) {
		t.Fatalf("cart discounts = %v, want [700 300]", got)
	}
}

func TestStacking_CartOnValueAfterLineDiscounts(t *testing.T) {
	// Line 1000, catalog 50% → 500 left. Cart 10% → 50, then fixed 600 → capped at 450.
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makePromo("c", "50%", true, false, always(), pct(50)),
		makeCartPromo("a", "10% cart", true, false, minCart(1, "EUR"), pct(10)),
		makeCartPromo("b", "600 off", true, false, minCart(1, "EUR"), fixed(600, "EUR")),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := cartDiscounts(pctx); !equalInts(got, []int64{50, 450}) {
		t.Fatalf("cart discounts = %v, want [50 450]", got)
	}
	if pctx.GrandTotal.Amount() != 0 {
		t.Errorf("GrandTotal = %d, want 0", pctx.GrandTotal.Amount())
	}
}

func TestStacking_CartPercentagesCompound(t *testing.T) {
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makeCartPromo("a", "10% A", true, false, minCart(1, "EUR"), pct(10)),
		makeCartPromo("b", "10% B", true, false, minCart(1, "EUR"), pct(10)),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := cartDiscounts(pctx); !equalInts(got, []int64{100, 90}) {
		t.Fatalf("cart discounts = %v, want [100 90]", got)
	}
}

func TestStacking_MinCartTotalUsesValueAfterLineDiscounts(t *testing.T) {
	// Line 1000, catalog 50% → 500 after line discounts.
	cases := []struct {
		name      string
		threshold int
		want      []int64
	}{
		{"above value after line discounts", 600, nil},
		{"equal to value after line discounts", 500, []int64{50}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
			err := promoPipeline([]promotion.Promotion{
				makePromo("c", "50%", true, false, always(), pct(50)),
				makeCartPromo("a", "10% cart", true, false, minCart(tc.threshold, "EUR"), pct(10)),
			}, nil).Execute(context.Background(), pctx)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if got := cartDiscounts(pctx); !equalInts(got, tc.want) {
				t.Fatalf("cart discounts = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStacking_MinCartTotalIgnoresEarlierCartDiscounts(t *testing.T) {
	// The threshold is checked before cart promotions, so an earlier cart
	// promotion does not make a later one ineligible. 1000 − 400 = 600 left; 10% → 60.
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err := promoPipeline([]promotion.Promotion{
		makeCartPromo("a", "400 off", true, false, minCart(1, "EUR"), fixed(400, "EUR")),
		makeCartPromo("b", "10% over 1000", true, false, minCart(1000, "EUR"), pct(10)),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := cartDiscounts(pctx); !equalInts(got, []int64{400, 60}) {
		t.Fatalf("cart discounts = %v, want [400 60]", got)
	}
}

func TestStacking_CartPluginActionGetsRemaining(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	var seen []int64
	err := reg.RegisterCartAction("half", "test", func(_ context.Context, _ []byte, subtotal shared.Money, currency string) (shared.Money, error) {
		seen = append(seen, subtotal.Amount())
		return shared.NewMoney(subtotal.Amount()/2, currency)
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	pctx := makePricingCtx(t, "EUR", makeItem(t, "v1", 1, 1000, "EUR"))
	err = promoPipeline([]promotion.Promotion{
		makeCartPromo("a", "300 off", true, false, minCart(1, "EUR"), fixed(300, "EUR")),
		makeCartPromo("b", "plugin half", true, false, minCart(1, "EUR"), map[string]string{"type": "half"}),
	}, reg).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !equalInts(seen, []int64{700}) {
		t.Errorf("plugin saw %v, want [700]", seen)
	}
	if got := cartDiscounts(pctx); !equalInts(got, []int64{300, 350}) {
		t.Fatalf("cart discounts = %v, want [300 350]", got)
	}
}

func TestStacking_FixedAmountsNeedMatchingCurrency(t *testing.T) {
	legacyFixed := map[string]interface{}{"type": "fixed", "amount": 100}
	legacyMin := map[string]interface{}{"type": "min_cart_total", "value": 1}
	cases := []struct {
		name  string
		promo promotion.Promotion
	}{
		{"catalog fixed EUR on JPY cart", makePromo("a", "EUR fixed", true, false, always(), fixed(100, "EUR"))},
		{"catalog fixed without currency", makePromo("a", "legacy fixed", true, false, always(), legacyFixed)},
		{"cart fixed EUR on JPY cart", makeCartPromo("a", "EUR fixed", true, false, minCart(1, "JPY"), fixed(100, "EUR"))},
		{"cart fixed without currency", makeCartPromo("a", "legacy fixed", true, false, minCart(1, "JPY"), legacyFixed)},
		{"min_cart_total EUR on JPY cart", makeCartPromo("a", "EUR min", true, false, minCart(1, "EUR"), pct(10))},
		{"min_cart_total without currency", makeCartPromo("a", "legacy min", true, false, legacyMin, pct(10))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pctx := makePricingCtx(t, "JPY", makeItem(t, "v1", 1, 1000, "JPY"))
			if err := promoPipeline([]promotion.Promotion{tc.promo}, nil).Execute(context.Background(), pctx); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if pctx.DiscountsTotal.Amount() != 0 {
				t.Errorf("DiscountsTotal = %d, want 0", pctx.DiscountsTotal.Amount())
			}
		})
	}

	// Same promotions with a matching currency do apply.
	pctx := makePricingCtx(t, "JPY", makeItem(t, "v1", 1, 1000, "JPY"))
	err := promoPipeline([]promotion.Promotion{
		makePromo("a", "JPY fixed", true, false, always(), fixed(100, "JPY")),
		makeCartPromo("b", "JPY cart", true, false, minCart(1, "JPY"), fixed(100, "JPY")),
	}, nil).Execute(context.Background(), pctx)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if pctx.DiscountsTotal.Amount() != 200 {
		t.Errorf("DiscountsTotal = %d, want 200", pctx.DiscountsTotal.Amount())
	}
}
