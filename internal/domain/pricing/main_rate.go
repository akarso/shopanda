package pricing

import (
	"fmt"
	"math"
	"sort"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// AdjustmentMetaRateBps is the Adjustment.Meta key a tax calculator sets to
// the VAT rate it applied to the line, in basis points (2300 = 23%). The core
// rate-table calculator always sets it. For a tax adjustment without it the
// rate is derived from the amount and the line net value.
const AdjustmentMetaRateBps = "rate_bps"

// LineNetAmount is the line value VAT is charged on: NetTotal, the line after
// its own discounts and its share of cart discounts (PR-1910). If the net
// cannot be computed (currency mismatch or overflow in adjustments) it falls
// back to Total; the tax step reports that error for the same line.
func LineNetAmount(item PricingItem) shared.Money {
	net, err := item.NetTotal()
	if err != nil {
		return item.Total
	}
	return net
}

// LineTaxRateBps returns the VAT rate on a line in basis points: the sum of
// its tax adjustments' rates. A line without tax adjustments has rate 0.
func LineTaxRateBps(item PricingItem) (int, error) {
	net := LineNetAmount(item)
	total := 0
	for _, adj := range item.Adjustments {
		if adj.Type != AdjustmentTax {
			continue
		}
		bps, ok, err := adjustmentRateBps(adj)
		if err != nil {
			return 0, fmt.Errorf("pricing: variant %s: %w", item.VariantID, err)
		}
		if !ok {
			bps = derivedRateBps(adj.Amount.Amount(), net.Amount())
		}
		total += bps
	}
	return total, nil
}

// MainTaxRateBps returns the order's main VAT rate (decision D7): the rate of
// the lines with the highest net value, summed per rate. A tie goes to the
// higher rate. No lines → 0.
func MainTaxRateBps(items []PricingItem) (int, error) {
	netByRate := make(map[int]int64, len(items))
	for _, item := range items {
		bps, err := LineTaxRateBps(item)
		if err != nil {
			return 0, err
		}
		n, cur := LineNetAmount(item).Amount(), netByRate[bps]
		if (n > 0 && cur > math.MaxInt64-n) || (n < 0 && cur < math.MinInt64-n) {
			return 0, fmt.Errorf("pricing: main rate: net total overflow")
		}
		netByRate[bps] = cur + n
	}
	main := 0
	var best int64
	found := false
	for bps, net := range netByRate {
		if !found || net > best || (net == best && bps > main) {
			main, best, found = bps, net, true
		}
	}
	return main, nil
}

func adjustmentRateBps(adj Adjustment) (int, bool, error) {
	raw, ok := adj.Meta[AdjustmentMetaRateBps]
	if !ok {
		return 0, false, nil
	}
	var bps int64
	switch v := raw.(type) {
	case int:
		bps = int64(v)
	case int64:
		bps = v
	case float64:
		if v != math.Trunc(v) {
			return 0, false, fmt.Errorf("tax adjustment %s: %s must be a whole number", adj.Code, AdjustmentMetaRateBps)
		}
		bps = int64(v)
	default:
		return 0, false, fmt.Errorf("tax adjustment %s: %s has type %T", adj.Code, AdjustmentMetaRateBps, raw)
	}
	if bps < 0 || bps > math.MaxInt32 {
		return 0, false, fmt.Errorf("tax adjustment %s: %s out of range", adj.Code, AdjustmentMetaRateBps)
	}
	return int(bps), true, nil
}

// derivedRateBps rounds tax/net to whole basis points for calculators that
// do not report the rate. A zero or negative net has no rate.
func derivedRateBps(taxAmount, net int64) int {
	if net <= 0 || taxAmount <= 0 {
		return 0
	}
	return int(math.Round(float64(taxAmount) * 10000 / float64(net)))
}

// RateTax is the VAT at one rate in a priced cart (PR-1913i).
type RateTax struct {
	RateBps int
	Amount  shared.Money
}

// TaxByRate sums a priced cart's VAT per rate, highest rate first: line tax
// at the line's rate (LineTaxRateBps), cart-level tax (shipping, fees) at
// the rate its calculator reported, else under rate 0. Rates with no VAT are
// left out.
func TaxByRate(pctx *PricingContext) ([]RateTax, error) {
	if pctx == nil {
		return nil, nil
	}
	sums := map[int]shared.Money{}
	add := func(bps int, amount shared.Money) error {
		cur, ok := sums[bps]
		if !ok {
			sums[bps] = amount
			return nil
		}
		next, err := cur.AddChecked(amount)
		if err != nil {
			return fmt.Errorf("pricing: tax by rate: %w", err)
		}
		sums[bps] = next
		return nil
	}
	for _, item := range pctx.Items {
		bps, err := LineTaxRateBps(item)
		if err != nil {
			return nil, err
		}
		for _, adj := range item.Adjustments {
			if adj.Type == AdjustmentTax {
				if err := add(bps, adj.Amount); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, adj := range pctx.Adjustments {
		if adj.Type != AdjustmentTax {
			continue
		}
		bps, _, err := adjustmentRateBps(adj)
		if err != nil {
			return nil, err
		}
		if err := add(bps, adj.Amount); err != nil {
			return nil, err
		}
	}
	out := make([]RateTax, 0, len(sums))
	for bps, amount := range sums {
		if amount.IsZero() {
			continue
		}
		out = append(out, RateTax{RateBps: bps, Amount: amount})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RateBps > out[j].RateBps })
	return out, nil
}
