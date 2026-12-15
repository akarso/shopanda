package catalog

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Weight is a hard product/variant field stored in whole grams (PR-1992).
// The admin enters and shows kilograms; shipping reads grams.

// MaxWeightGrams is the largest storable weight (1000 t; the column is INTEGER).
const MaxWeightGrams int64 = 1_000_000_000

// ErrInvalidWeight is returned for a weight that is not a non-negative number
// of kilograms with at most three decimals (whole grams).
var ErrInvalidWeight = errors.New("weight must be a number of kilograms, e.g. 1,25 or 1.25 (at most 3 decimals)")

// DefaultHasWeight is the "this item has weight" default for a product type:
// true for physical types, false for virtual and downloadable.
func DefaultHasWeight(t Type) bool {
	return t.RequiresPhysicalShipping()
}

// ParseWeightKg reads kilograms written with a comma or a dot ("1,25",
// "1.25", "2") and returns whole grams. Blank input returns nil (no weight).
func ParseWeightKg(raw string) (*int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	s = strings.ReplaceAll(s, ",", ".")
	whole, frac, _ := strings.Cut(s, ".")
	if strings.Contains(frac, ".") || len(frac) > 3 || (whole == "" && frac == "") || !digitsOnly(whole) || !digitsOnly(frac) {
		return nil, ErrInvalidWeight
	}
	if len(whole) > 10 {
		return nil, ErrInvalidWeight
	}
	var kg int64
	if whole != "" {
		n, err := strconv.ParseInt(whole, 10, 64)
		if err != nil {
			return nil, ErrInvalidWeight
		}
		kg = n
	}
	var g int64
	if frac != "" {
		n, err := strconv.ParseInt((frac + "00")[:3], 10, 64)
		if err != nil {
			return nil, ErrInvalidWeight
		}
		g = n
	}
	total := kg*1000 + g
	if total > MaxWeightGrams {
		return nil, ErrInvalidWeight
	}
	return &total, nil
}

// ErrInvalidWeightLb is ErrInvalidWeight for a weight entered in pounds.
var ErrInvalidWeightLb = errors.New("weight must be a number of pounds, e.g. 1,5 or 1.5 (at most 3 decimals)")

// Pounds to grams: 1 lb = 453.59237 g exactly, as a fraction of integers.
const (
	gramsPerLbNum = 45_359_237
	gramsPerLbDen = 100_000_000 // per milli-pound: 0.45359237 g
)

// maxMilliLb keeps milli × gramsPerLbNum inside int64; MaxWeightGrams is
// checked on the result.
const maxMilliLb = (1<<63 - 1) / gramsPerLbNum

// ParseWeightLb reads pounds written with a comma or a dot ("1,5", "1.5",
// "2", at most 3 decimals) and returns whole grams, rounded half up
// (PR-2215). Blank input returns nil (no weight).
func ParseWeightLb(raw string) (*int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	s = strings.ReplaceAll(s, ",", ".")
	whole, frac, _ := strings.Cut(s, ".")
	if strings.Contains(frac, ".") || len(frac) > 3 || (whole == "" && frac == "") || !digitsOnly(whole) || !digitsOnly(frac) || len(whole) > 10 {
		return nil, ErrInvalidWeightLb
	}
	milli, err := strconv.ParseInt(whole+(frac + "000")[:3], 10, 64)
	if err != nil || milli > maxMilliLb {
		return nil, ErrInvalidWeightLb
	}
	g := (milli*gramsPerLbNum + gramsPerLbDen/2) / gramsPerLbDen
	if g > MaxWeightGrams {
		return nil, ErrInvalidWeightLb
	}
	return &g, nil
}

// FormatWeightLb shows grams as pounds with up to 3 decimals and a dot
// ("2.756", "100"). A thousandth of a pound is under half a gram, so
// ParseWeightLb reads it back to the same grams.
func FormatWeightLb(g int64) string {
	// milli = round(g × 10⁸ / 45359237), half up.
	milli := (g*gramsPerLbDen*2 + gramsPerLbNum) / (gramsPerLbNum * 2)
	s := fmt.Sprintf("%d.%03d", milli/1000, milli%1000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// FormatWeightKg shows grams as kilograms with a dot and no trailing zeros.
func FormatWeightKg(g int64) string {
	s := fmt.Sprintf("%d.%03d", g/1000, g%1000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// ValidateWeightGrams checks a stored weight (nil = not entered).
func ValidateWeightGrams(g *int64) error {
	if g != nil && (*g < 0 || *g > MaxWeightGrams) {
		return ErrInvalidWeight
	}
	return nil
}

// ShipsByWeight reports whether weight-based shipping counts this product:
// "this item has weight" is on and the type is physical. A virtual or
// downloadable product never counts, whatever the stored flag says.
func (p Product) ShipsByWeight() bool {
	return p.HasWeight && p.Type.RequiresPhysicalShipping()
}

// CartWeight sums line weights for shipping. Lines whose product does not
// ship by weight are skipped. A line that should count but has no weight
// (variant weight, else product weight) sets Unknown: the total is then a
// lower bound, never a silent zero.
type CartWeight struct {
	Grams   int64
	Unknown bool
}

// Add counts quantity units of variant v of product p. A nil product (deleted
// meanwhile) makes the weight unknown.
func (w *CartWeight) Add(p *Product, v *Variant, quantity int) {
	if p == nil {
		w.Unknown = true
		return
	}
	if !p.ShipsByWeight() || quantity <= 0 {
		return
	}
	g := p.WeightGrams
	if v != nil && v.WeightGrams != nil {
		g = v.WeightGrams
	}
	if g == nil {
		w.Unknown = true
		return
	}
	w.Grams += *g * int64(quantity)
}
