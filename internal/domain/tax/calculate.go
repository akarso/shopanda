package tax

import (
	"fmt"
	"math"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Calculate computes the tax amount for the given price and rate, rounded
// half-up to the minor unit (half away from zero for negative prices).
// In exclusive mode, tax = round(price * rate / 10000).
// In inclusive mode, tax = round(price * rate / (10000 + rate)); the caller
// takes net = price - tax, so net + tax equals the gross price exactly.
// All arithmetic is integer; an overflowing product returns an error.
func Calculate(price shared.Money, rate TaxRate, mode TaxMode) (shared.Money, error) {
	if !mode.IsValid() {
		return shared.Money{}, fmt.Errorf("tax: invalid mode: %q", mode)
	}

	amount := price.Amount()
	currency := price.Currency()
	abs := amount
	if abs < 0 {
		abs = -abs
	}
	r := int64(rate.Rate)

	var taxAbs int64
	switch mode {
	case ModeExclusive:
		if r != 0 && abs > math.MaxInt64/r {
			return shared.Money{}, fmt.Errorf("tax: exclusive calculation overflow")
		}
		taxAbs = divRoundHalfUp(abs*r, 10000)
	case ModeInclusive:
		if abs > math.MaxInt64/10000 || (r != 0 && abs > math.MaxInt64/r) {
			return shared.Money{}, fmt.Errorf("tax: inclusive calculation overflow")
		}
		taxAbs = divRoundHalfUp(abs*r, 10000+r)
	}

	taxAmount := taxAbs
	if amount < 0 {
		taxAmount = -taxAbs
	}
	return shared.NewMoney(taxAmount, currency)
}

// divRoundHalfUp returns n / d rounded half-up, for n >= 0 and d > 0.
// It compares the remainder against the divisor, so it never adds to n.
func divRoundHalfUp(n, d int64) int64 {
	q := n / d
	if rem := n % d; rem >= d-rem {
		q++
	}
	return q
}
