package locale

import (
	"strconv"
	"strings"
)

// MajorUnits is the machine form of a minor-unit amount: major units with
// the currency's ISO decimals, a dot and no grouping. "1234.50" (EUR),
// "1235" (JPY), "1.234" (KWD). For JSON-LD, CSV and form values, never
// for shoppers (use Formatter.Money). A code the ISO table does not know
// gets 2 decimals.
func MajorUnits(amount int64, currency string) string {
	return scaledDecimal(amount, Exponent(currency))
}

// scaledDecimal writes n / 10^exp as a plain decimal string ("1.50").
func scaledDecimal(n int64, exp int) string {
	sign := ""
	// Work on the decimal string so math.MinInt64 does not overflow.
	digits := strconv.FormatInt(n, 10)
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	if exp == 0 {
		return sign + digits
	}
	if len(digits) <= exp {
		digits = strings.Repeat("0", exp-len(digits)+1) + digits
	}
	cut := len(digits) - exp
	return sign + digits[:cut] + "." + digits[cut:]
}
