package pricing_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func splitCtx(t *testing.T, totals []int64, cartDiscounts ...int64) *pricing.PricingContext {
	t.Helper()
	pctx, err := pricing.NewPricingContext("EUR")
	if err != nil {
		t.Fatal(err)
	}
	for i, total := range totals {
		item, err := pricing.NewPricingItem("v"+string(rune('1'+i)), 1, shared.MustNewMoney(total, "EUR"))
		if err != nil {
			t.Fatal(err)
		}
		pctx.Items = append(pctx.Items, item)
	}
	for i, d := range cartDiscounts {
		adj, err := pricing.NewAdjustment(pricing.AdjustmentDiscount, "promo.c"+string(rune('1'+i)), shared.MustNewMoney(d, "EUR"))
		if err != nil {
			t.Fatal(err)
		}
		pctx.Adjustments = append(pctx.Adjustments, adj)
	}
	return &pctx
}

func shares(pctx *pricing.PricingContext) []int64 {
	out := make([]int64, len(pctx.Items))
	for i, item := range pctx.Items {
		out[i] = item.CartDiscount.Amount()
	}
	return out
}

func assertShares(t *testing.T, got, want []int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("shares = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("shares = %v, want %v", got, want)
		}
	}
}

func applySplit(t *testing.T, pctx *pricing.PricingContext) {
	t.Helper()
	if err := pricing.NewCartDiscountSplitStep().Apply(context.Background(), pctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}

func TestCartDiscountSplitStep_Name(t *testing.T) {
	if got := pricing.NewCartDiscountSplitStep().Name(); got != "cart_discount_split" {
		t.Errorf("Name() = %q", got)
	}
}

func TestCartDiscountSplitStep_Proportional(t *testing.T) {
	// 10% of 6000 = 600.
	pctx := splitCtx(t, []int64{1000, 2000, 3000}, 600)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{100, 200, 300})
}

func TestCartDiscountSplitStep_LargestRemainder(t *testing.T) {
	pctx := splitCtx(t, []int64{333, 333, 333}, 100)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{34, 33, 33})
}

func TestCartDiscountSplitStep_LargestRemainderPicksBiggestFraction(t *testing.T) {
	// 10 over 100/200/700: exact 1, 2, 7 → no leftover.
	// 10 over 150/150/700: 1.5, 1.5, 7 → leftover 1 goes to the first tie.
	pctx := splitCtx(t, []int64{150, 150, 700}, 10)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{2, 1, 7})

	// 5 over 100/300/600: 0.5, 1.5, 3 → floors 0,1,3, leftover 1, tie → first.
	pctx = splitCtx(t, []int64{100, 300, 600}, 5)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{1, 1, 3})

	// 7 over 100/300/600: 0.7, 2.1, 4.2 → floors 0,2,4, leftover 1 → first line (0.7).
	pctx = splitCtx(t, []int64{100, 300, 600}, 7)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{1, 2, 4})
}

func TestCartDiscountSplitStep_ZeroValueLineGetsNothing(t *testing.T) {
	pctx := splitCtx(t, []int64{500, 0, 500}, 101)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{51, 0, 50})
}

func TestCartDiscountSplitStep_WeightsUseLineDiscounts(t *testing.T) {
	pctx := splitCtx(t, []int64{1000, 1000}, 100)
	// Line 1 is fully discounted by a catalog promotion: value 0.
	catalog, _ := pricing.NewAdjustment(pricing.AdjustmentDiscount, "promo.cat", shared.MustNewMoney(1000, "EUR"))
	pctx.Items[0].Adjustments = append(pctx.Items[0].Adjustments, catalog)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{0, 100})
}

func TestCartDiscountSplitStep_SumsAllCartDiscounts(t *testing.T) {
	pctx := splitCtx(t, []int64{1000, 3000}, 100, 300)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{100, 300})
}

func TestCartDiscountSplitStep_LineLimitedDiscount(t *testing.T) {
	// 300 off lines 1 and 3 only: split 100/200 by their value; line 2 gets none.
	pctx := splitCtx(t, []int64{1000, 5000, 2000}, 300)
	pctx.Adjustments[0].Lines = []int{0, 2}
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{100, 0, 200})
}

func TestCartDiscountSplitStep_LineLimitedBeforeWholeCart(t *testing.T) {
	// Whole-cart 1000 comes first in order, then 1000 off line 1 only. The
	// line-limited discount takes line 1 first; the whole-cart discount is
	// split over the value left (line 2).
	pctx := splitCtx(t, []int64{1000, 1000}, 1000, 1000)
	pctx.Adjustments[1].Lines = []int{0}
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{1000, 1000})
	if pctx.Adjustments[0].Amount.Amount() != 1000 || pctx.Adjustments[1].Amount.Amount() != 1000 {
		t.Errorf("adjustments = %d, %d; want 1000, 1000 (none capped)",
			pctx.Adjustments[0].Amount.Amount(), pctx.Adjustments[1].Amount.Amount())
	}
}

func TestCartDiscountSplitStep_LineLimitedCappedAtLines(t *testing.T) {
	// 800 off line 1 (value 500): capped at 500, line 2 untouched.
	pctx := splitCtx(t, []int64{500, 2000}, 800)
	pctx.Adjustments[0].Lines = []int{0}
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{500, 0})
	if got := pctx.Adjustments[0].Amount.Amount(); got != 500 {
		t.Errorf("adjustment = %d, want 500 (capped)", got)
	}
}

func TestCartDiscountSplitStep_LineLimitedBadIndex(t *testing.T) {
	pctx := splitCtx(t, []int64{500}, 100)
	pctx.Adjustments[0].Lines = []int{1}
	if err := pricing.NewCartDiscountSplitStep().Apply(context.Background(), pctx); err == nil {
		t.Fatal("line index out of range must fail")
	}
}

func TestCartDiscountSplitStep_IgnoresNonDiscountAdjustments(t *testing.T) {
	pctx := splitCtx(t, []int64{1000})
	fee, _ := pricing.NewAdjustment(pricing.AdjustmentFee, "fee", shared.MustNewMoney(50, "EUR"))
	pctx.Adjustments = append(pctx.Adjustments, fee)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{0})
}

func TestCartDiscountSplitStep_CapsAtCartValue(t *testing.T) {
	// Stacked cart discounts 700 + 600 on a 1000 cart: the second is cut to 300.
	pctx := splitCtx(t, []int64{400, 600}, 700, 600)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{400, 600})
	if got := pctx.Adjustments[0].Amount.Amount(); got != 700 {
		t.Errorf("first adjustment = %d, want 700", got)
	}
	if got := pctx.Adjustments[1].Amount.Amount(); got != 300 {
		t.Errorf("second adjustment = %d, want 300 (capped)", got)
	}
	for i, item := range pctx.Items {
		net, err := item.NetTotal()
		if err != nil {
			t.Fatal(err)
		}
		if !net.IsZero() {
			t.Errorf("line %d net = %d, want 0", i, net.Amount())
		}
	}

	if err := pricing.NewFinalizeStep().Apply(context.Background(), pctx); err != nil {
		t.Fatal(err)
	}
	if pctx.DiscountsTotal.Amount() != 1000 || pctx.GrandTotal.Amount() != 0 {
		t.Errorf("discounts = %d, grand = %d; want 1000, 0", pctx.DiscountsTotal.Amount(), pctx.GrandTotal.Amount())
	}
}

func TestCartDiscountSplitStep_Idempotent(t *testing.T) {
	pctx := splitCtx(t, []int64{333, 333, 333}, 100)
	applySplit(t, pctx)
	applySplit(t, pctx)
	assertShares(t, shares(pctx), []int64{34, 33, 33})
}

func TestCartDiscountSplitStep_NoOverflowOnLargeAmounts(t *testing.T) {
	big := int64(3_000_000_000_000_000_000)
	pctx := splitCtx(t, []int64{big, big}, big-1)
	applySplit(t, pctx)
	got := shares(pctx)
	if got[0]+got[1] != big-1 {
		t.Fatalf("shares %v do not sum to %d", got, big-1)
	}
	if got[0] != big/2 || got[1] != big/2-1 {
		t.Errorf("shares = %v", got)
	}
}

func TestCartDiscountSplitStep_GrandTotalIsSumOfNet(t *testing.T) {
	pctx := splitCtx(t, []int64{1000, 2000, 3000}, 600)
	pipeline := pricing.NewPipeline(pricing.NewCartDiscountSplitStep(), pricing.NewFinalizeStep())
	if err := pipeline.Execute(context.Background(), pctx); err != nil {
		t.Fatal(err)
	}
	var sumNet int64
	for _, item := range pctx.Items {
		net, err := item.NetTotal()
		if err != nil {
			t.Fatal(err)
		}
		sumNet += net.Amount()
	}
	if sumNet != 5400 {
		t.Errorf("sum net = %d, want 5400", sumNet)
	}
	// The cart discount is counted once, not again per line.
	if pctx.DiscountsTotal.Amount() != 600 {
		t.Errorf("DiscountsTotal = %d, want 600", pctx.DiscountsTotal.Amount())
	}
	if pctx.GrandTotal.Amount() != sumNet {
		t.Errorf("GrandTotal = %d, want %d", pctx.GrandTotal.Amount(), sumNet)
	}
}

func TestPricingItem_NetTotal(t *testing.T) {
	item, _ := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(1000, "EUR"))
	// Zero-value CartDiscount (split not run) is treated as zero.
	if net, err := item.NetTotal(); err != nil || net.Amount() != 1000 {
		t.Fatalf("net = %v, %v; want 1000", net, err)
	}
	disc, _ := pricing.NewAdjustment(pricing.AdjustmentDiscount, "promo.cat", shared.MustNewMoney(200, "EUR"))
	tax, _ := pricing.NewAdjustment(pricing.AdjustmentTax, "tax", shared.MustNewMoney(99, "EUR"))
	item.Adjustments = []pricing.Adjustment{disc, tax}
	item.CartDiscount = shared.MustNewMoney(300, "EUR")
	if net, err := item.NetTotal(); err != nil || net.Amount() != 500 {
		t.Fatalf("net = %v, %v; want 500", net, err)
	}
	// Never below zero.
	item.CartDiscount = shared.MustNewMoney(5000, "EUR")
	if net, err := item.NetTotal(); err != nil || net.Amount() != 0 {
		t.Fatalf("net = %v, %v; want 0", net, err)
	}
}

func TestSplitByWeight(t *testing.T) {
	// PR-1917: exploded bundle discount over component lines.
	got, err := pricing.SplitByWeight(333, []int64{1200, 800})
	if err != nil {
		t.Fatalf("SplitByWeight: %v", err)
	}
	if got[0] != 200 || got[1] != 133 {
		t.Fatalf("shares = %v, want [200 133]", got)
	}
	got, err = pricing.SplitByWeight(100, []int64{333, 0, 333, 333})
	if err != nil {
		t.Fatalf("SplitByWeight: %v", err)
	}
	if got[0] != 34 || got[1] != 0 || got[2] != 33 || got[3] != 33 {
		t.Fatalf("shares = %v, want [34 0 33 33]", got)
	}
	if _, err := pricing.SplitByWeight(101, []int64{50, 50}); err == nil {
		t.Fatal("amount above the weight total must fail")
	}
	if _, err := pricing.SplitByWeight(-1, []int64{50}); err == nil {
		t.Fatal("negative amount must fail")
	}
}
