// Package locale formats values a shopper reads (money today; dates, numbers
// and weight in later Phase 22 PRs) for a format locale such as "en-US" or
// "pl-PL". Machine formats (JSON, CSV, JSON-LD, form values) never go through
// it.
package locale

import (
	"fmt"
	"strings"

	"github.com/bojanz/currency"
	"golang.org/x/text/language"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// defaultExponent is used for a currency code the ISO table does not know.
const defaultExponent = 2

// Tag returns the format locale for a store or order language and a store
// country: ("en", "US") → "en-US". A missing or invalid country gives the
// language alone; a missing or invalid language gives "".
func Tag(lang, country string) string {
	tag, err := language.Parse(strings.TrimSpace(lang))
	if err != nil {
		return ""
	}
	base, conf := tag.Base()
	if conf < language.High {
		return ""
	}
	region, err := language.ParseRegion(strings.TrimSpace(country))
	if err != nil || !region.IsCountry() {
		return base.String()
	}
	return base.String() + "-" + region.String()
}

// Exponent returns the ISO 4217 minor-unit digits of code (EUR 2, JPY 0,
// KWD 3). A code the ISO table does not know gets 2.
func Exponent(code string) int {
	digits, ok := currency.GetDigits(strings.ToUpper(strings.TrimSpace(code)))
	if !ok {
		return defaultExponent
	}
	return int(digits)
}

// Formatter formats values for one format locale. The zero value is not
// usable; build one with New. A Formatter is safe for concurrent use.
type Formatter struct {
	tag   string
	money *currency.Formatter
}

// New returns a Formatter for a BCP 47 tag ("pl-PL"). An empty or unknown tag
// formats like English ("en").
func New(tag string) Formatter {
	tag = strings.TrimSpace(tag)
	return Formatter{tag: tag, money: currency.NewFormatter(currency.NewLocale(tag))}
}

// Tag returns the format locale the Formatter was built with.
func (f Formatter) Tag() string {
	return f.tag
}

// Money formats m in major units with the locale's symbol, separators and
// pattern, using the currency's ISO decimals: "$1,234.50", "1234,50 zł",
// "¥1,235". A currency the ISO table does not know falls back to
// "1234.50 XXX" (2 decimals, no grouping).
func (f Formatter) Money(m shared.Money) string {
	amount, err := currency.NewAmountFromInt64(m.Amount(), m.Currency())
	if err != nil {
		return fallbackMoney(m)
	}
	return f.money.Format(amount)
}

func fallbackMoney(m shared.Money) string {
	n := m.Amount()
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	return fmt.Sprintf("%s%d.%02d %s", sign, n/100, n%100, m.Currency())
}
