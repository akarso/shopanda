package extapi

import (
	"context"
	"fmt"
	"math"
)

// TaxMode determines how tax is applied to a price.
type TaxMode string

const (
	// TaxModeExclusive means tax is added on top of the price.
	TaxModeExclusive TaxMode = "exclusive"
	// TaxModeInclusive means the price already includes tax.
	TaxModeInclusive TaxMode = "inclusive"
)

// IsValid reports whether m is a recognised tax mode.
func (m TaxMode) IsValid() bool {
	switch m {
	case TaxModeExclusive, TaxModeInclusive:
		return true
	}
	return false
}

// TaxRate defines the tax percentage for a country + tax class combination,
// optionally scoped to a store. An empty StoreID means the global/default
// rate. Rate is stored as basis points (e.g. 2100 = 21.00%).
type TaxRate struct {
	ID      string
	Country string
	Class   string
	StoreID string
	Rate    int
}

// Percentage returns the rate as a float64 percentage (e.g. 21.00 for 2100 bps).
func (r TaxRate) Percentage() float64 {
	return float64(r.Rate) / 100.0
}

// CalculateTax computes the tax amount for price at rate under mode, rounded
// half-up to the minor unit (half away from zero for negative prices).
// Exclusive: tax = round(price * rate / 10000). Inclusive: tax =
// round(price * rate / (10000 + rate)); net = price - tax, so net + tax is the
// gross price exactly. Same formula as the core tax engine.
func CalculateTax(price Money, rate TaxRate, mode TaxMode) (Money, error) {
	if !mode.IsValid() {
		return Money{}, fmt.Errorf("extapi: tax: invalid mode: %q", mode)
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
	case TaxModeExclusive:
		if r != 0 && abs > math.MaxInt64/r {
			return Money{}, fmt.Errorf("extapi: tax: exclusive calculation overflow")
		}
		taxAbs = taxDivRoundHalfUp(abs*r, 10000)
	case TaxModeInclusive:
		if abs > math.MaxInt64/10000 || (r != 0 && abs > math.MaxInt64/r) {
			return Money{}, fmt.Errorf("extapi: tax: inclusive calculation overflow")
		}
		taxAbs = taxDivRoundHalfUp(abs*r, 10000+r)
	}

	taxAmount := taxAbs
	if amount < 0 {
		taxAmount = -taxAbs
	}
	return NewMoney(taxAmount, currency)
}

// taxDivRoundHalfUp returns n / d rounded half-up, for n >= 0 and d > 0.
func taxDivRoundHalfUp(n, d int64) int64 {
	q := n / d
	if rem := n % d; rem >= d-rem {
		q++
	}
	return q
}

// TaxCalculator applies tax to a pricing context during the pricing pipeline.
// Register via Host.RegisterTaxCalculator.
type TaxCalculator interface {
	Calculate(ctx context.Context, pctx PricingContext) error
}
