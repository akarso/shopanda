package locale

import "github.com/bojanz/currency"

// Exact conversion factors, scaled to integers: 1 lb = 453.59237 g and
// 1 oz = 28.349523125 g.
const (
	gramsPerLbE5  = 45359237    // grams per pound × 10^5
	gramsPerOzE9  = 28349523125 // grams per ounce × 10^9
	ouncesPerLb   = 16
	gramsUnder1Lb = 453 // 453.59237 g: below this a weight shows in ounces
	unitSeparator = " "
)

// Weight formats whole grams for shoppers in the Formatter's unit with the
// locale's separators (PR-2213):
//   - kg: up to 3 decimals, "1.25 kg", "1,25 kg" (pl).
//   - lb (Q2): pounds with up to 2 decimals, "1.5 lb"; under 1 lb whole
//     ounces, "8 oz". A positive weight shows at least 1 oz, and 16 oz
//     shows as 1 lb.
//
// Weight is stored in grams; this is display only. Machine formats (CSV,
// API) keep kg.
func (f Formatter) Weight(grams int64) string {
	if f.weight != WeightLb {
		return f.decimal(grams, 3) + unitSeparator + "kg"
	}
	if grams <= gramsUnder1Lb {
		oz := roundDiv(grams*1_000_000_000, gramsPerOzE9)
		if oz < ouncesPerLb {
			if oz == 0 && grams > 0 {
				oz = 1
			}
			return f.decimal(oz, 0) + unitSeparator + "oz"
		}
	}
	hundredths := roundDiv(grams*10_000_000, gramsPerLbE5) // grams × 100 / 453.59237
	return f.decimal(hundredths, 2) + unitSeparator + "lb"
}

// decimal formats n / 10^exp with the locale's separators and no trailing
// zeros.
func (f Formatter) decimal(n int64, exp int) string {
	s := scaledDecimal(n, exp)
	if f.number == nil {
		return s
	}
	amount, err := currency.NewAmount(s, "USD") // the code is not shown
	if err != nil {
		return s
	}
	return f.number.Format(amount)
}

// roundDiv is n / d rounded half up, for n ≥ 0 and d > 0.
func roundDiv(n, d int64) int64 {
	return (n + d/2) / d
}

// Percent formats a rate in basis points as a percentage number with the
// locale's separators and no trailing zeros: 2300 → "23", 550 → "5,5"
// (pl). The caller adds the "%" (PR-1913d).
func (f Formatter) Percent(bps int) string {
	return f.decimal(int64(bps), 2)
}
