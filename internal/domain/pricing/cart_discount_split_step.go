package pricing

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"sort"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// CartDiscountSplitStep splits the cart-level discount adjustments across
// lines in proportion to each line's value after its own discounts. It
// sets PricingItem.CartDiscount so later steps (tax) can use the line's
// NetTotal. Run it after the promotion steps and before tax.
//
// Rules:
//   - Shares use the largest-remainder method, so they sum exactly to the
//     cart discount. Ties go to the earlier line.
//   - Lines with zero value get nothing; no line gets more than its value.
//   - Cart discounts above the cart's remaining value are capped: discount
//     adjustments are taken in order and the ones that do not fit are
//     reduced (down to zero), so DiscountsTotal matches what was split.
//
// The cart-level adjustments stay on PricingContext.Adjustments, so
// FinalizeStep counts each discount once. Apply resets every share first,
// so running it twice gives the same result.
type CartDiscountSplitStep struct{}

// NewCartDiscountSplitStep returns a new CartDiscountSplitStep.
func NewCartDiscountSplitStep() *CartDiscountSplitStep {
	return &CartDiscountSplitStep{}
}

func (s *CartDiscountSplitStep) Name() string { return "cart_discount_split" }

// Apply splits the cart-level discounts onto pctx.Items.
func (s *CartDiscountSplitStep) Apply(_ context.Context, pctx *PricingContext) error {
	zero, err := shared.Zero(pctx.Currency)
	if err != nil {
		return fmt.Errorf("cart discount split: %w", err)
	}

	weights := make([]int64, len(pctx.Items))
	value := zero
	for i := range pctx.Items {
		item := &pctx.Items[i]
		item.CartDiscount = zero
		w, err := item.discountedTotal()
		if err != nil {
			return fmt.Errorf("cart discount split: variant %s: %w", item.VariantID, err)
		}
		value, err = value.Add(w)
		if err != nil {
			return fmt.Errorf("cart discount split: variant %s: %w", item.VariantID, err)
		}
		weights[i] = w.Amount()
	}

	discount, err := capCartDiscounts(pctx, value.Amount())
	if err != nil {
		return fmt.Errorf("cart discount split: %w", err)
	}

	shares := splitLargestRemainder(discount, weights, value.Amount())
	for i, share := range shares {
		m, err := shared.NewMoney(share, pctx.Currency)
		if err != nil {
			return fmt.Errorf("cart discount split: %w", err)
		}
		pctx.Items[i].CartDiscount = m
	}
	return nil
}

// capCartDiscounts reduces positive cart-level discount adjustments, in
// order, so their sum does not exceed limit. It returns that sum.
func capCartDiscounts(pctx *PricingContext, limit int64) (int64, error) {
	remaining := limit
	var total int64
	for j := range pctx.Adjustments {
		adj := &pctx.Adjustments[j]
		if adj.Type != AdjustmentDiscount || !adj.Amount.IsPositive() {
			continue
		}
		if adj.Amount.Currency() != pctx.Currency {
			return 0, fmt.Errorf("adjustment %q: currency %s, want %s", adj.Code, adj.Amount.Currency(), pctx.Currency)
		}
		if adj.Amount.Amount() > remaining {
			capped, err := shared.NewMoney(remaining, pctx.Currency)
			if err != nil {
				return 0, err
			}
			adj.Amount = capped
		}
		remaining -= adj.Amount.Amount()
		total += adj.Amount.Amount()
	}
	return total, nil
}

// splitLargestRemainder splits amount over weights in proportion to
// weight/total. Requires 0 <= amount <= total and the sum of positive
// weights == total. Each share is floor(amount*w/total); the units left
// over go one each to the largest remainders, earlier index first.
func splitLargestRemainder(amount int64, weights []int64, total int64) []int64 {
	shares := make([]int64, len(weights))
	if amount <= 0 || total <= 0 {
		return shares
	}
	rems := make([]uint64, len(weights))
	allocated := int64(0)
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		// amount <= total and w <= total, so hi < total and Div64 is safe.
		hi, lo := bits.Mul64(uint64(amount), uint64(w))
		q, r := bits.Div64(hi, lo, uint64(total))
		shares[i] = int64(q)
		rems[i] = r
		allocated += int64(q)
	}

	order := make([]int, 0, len(weights))
	for i, r := range rems {
		if r > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return rems[order[a]] > rems[order[b]] })

	left := amount - allocated
	for k := 0; k < len(order) && int64(k) < left; k++ {
		shares[order[k]]++
	}
	return shares
}

// SplitByWeight splits amount over weights in proportion to each weight,
// with the same largest-remainder rule as the cart discount split (ties go
// to the earlier index), so the shares sum exactly to amount. Zero or
// negative weights get nothing. amount must be between 0 and the sum of the
// positive weights. Checkout uses it to spread an exploded bundle line's
// discount over its component lines (PR-1917).
func SplitByWeight(amount int64, weights []int64) ([]int64, error) {
	var total int64
	for _, w := range weights {
		if w <= 0 {
			continue
		}
		if total > math.MaxInt64-w {
			return nil, fmt.Errorf("split by weight: weight total overflows")
		}
		total += w
	}
	if amount < 0 || amount > total {
		return nil, fmt.Errorf("split by weight: amount %d outside 0..%d", amount, total)
	}
	return splitLargestRemainder(amount, weights, total), nil
}
