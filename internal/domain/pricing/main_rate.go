package pricing

import (
	"fmt"
	"math"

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
