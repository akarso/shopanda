// Package locale formats values a shopper reads (money and dates; numbers
// and weight in later Phase 22 PRs) for a format locale such as "en-US" or
// "pl-PL" and a time zone, and resolves a store's regional settings.
// Machine formats (JSON, CSV, JSON-LD, form values) never go through it.
package locale

import (
	"strings"
	"time"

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
	tag    string
	money  *currency.Formatter
	number *currency.Formatter // plain numbers (weight), no currency
	loc    *time.Location      // nil = UTC
	weight string              // WeightKg or WeightLb; "" = kg
}

// New returns a Formatter for a BCP 47 tag ("pl-PL"). An empty or unknown tag
// formats like English ("en").
func New(tag string) Formatter {
	tag = strings.TrimSpace(tag)
	loc := currency.NewLocale(tag)
	number := currency.NewFormatter(loc)
	number.CurrencyDisplay = currency.DisplayNone
	number.MinDigits = 0
	number.MaxDigits = 3
	return Formatter{tag: tag, money: currency.NewFormatter(loc), number: number}
}

// WithWeightUnit returns a copy of f that shows weight in unit (WeightKg or
// WeightLb, PR-2213). Anything else shows kg.
func (f Formatter) WithWeightUnit(unit string) Formatter {
	f.weight = unit
	return f
}

// In returns a copy of f that takes calendar days in loc (the store time
// zone, PR-2211). A nil loc means UTC.
func (f Formatter) In(loc *time.Location) Formatter {
	f.loc = loc
	return f
}

// ForSettings returns the Formatter of a store's regional settings: its
// format locale and time zone.
func ForSettings(s Settings) Formatter {
	return New(s.Format).In(s.TimeZone).WithWeightUnit(s.WeightUnit)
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
	return MajorUnits(m.Amount(), m.Currency()) + " " + m.Currency()
}
