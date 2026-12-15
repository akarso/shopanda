package storefront

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
)

// storefrontLocale returns the formatter for the request store: its format
// locale ("pl-PL" → "1234,50 zł", "15.12.2026"; PR-2202, PR-2203) and time
// zone (PR-2211), from its regional settings. Without RegionalMiddleware
// the store language and country format and days are UTC; no store formats
// money like English and dates as ISO.
func storefrontLocale(ctx context.Context) locale.Formatter {
	if s, ok := httpshared.RegionalSettings(ctx); ok {
		return locale.ForSettings(s)
	}
	st := store.FromContext(ctx)
	if st == nil {
		return locale.New("")
	}
	return locale.New(locale.Tag(st.Language, st.Country))
}

// storefrontLocaleData is the request store's regional settings for
// templates (PR-2216): the setting, else the store country's default (CLDR),
// else Monday without a store.
func storefrontLocaleData(ctx context.Context) StorefrontLocaleData {
	s, ok := httpshared.RegionalSettings(ctx)
	if !ok {
		ref := locale.StoreRef{}
		if st := store.FromContext(ctx); st != nil {
			ref = locale.StoreRef{ID: st.ID, Language: st.Language, Country: st.Country}
		}
		s = locale.DefaultSettings(ref)
	}
	return StorefrontLocaleData{FirstDayOfWeek: strings.ToLower(s.FirstDayOfWeek.String())}
}

// formatStorefrontMoney formats minor units for shoppers. An empty currency
// is EUR; a code that is not a currency keeps the old "XXX 12.34" text.
func formatStorefrontMoney(money locale.Formatter, amount int64, currency string) string {
	if currency == "" {
		currency = "EUR"
	}
	m, err := shared.NewMoney(amount, currency)
	if err != nil {
		return fmt.Sprintf("%s %.2f", currency, float64(amount)/100.0)
	}
	return money.Money(m)
}

// withOmnibusText adds shopper text next to the machine strings of each
// price_indication block: lowest_30d_text and current_text (PR-2202). The
// machine values (lowest_30d_price, current_price, currency) stay, so the
// JSON API and themes that print them are unchanged. sell_price is already
// display text.
func withOmnibusText(money locale.Formatter, blocks []composition.Block) {
	for i := range blocks {
		data := blocks[i].Data
		if data == nil || blocks[i].Type != "price_indication" {
			continue
		}
		currency, _ := data["currency"].(string)
		for key, textKey := range map[string]string{"lowest_30d_price": "lowest_30d_text", "current_price": "current_text"} {
			raw, _ := data[key].(string)
			if text := omnibusText(money, raw, currency); text != "" {
				data[textKey] = text
			}
		}
	}
}

// omnibusText formats a machine major-unit string ("12.99") for shoppers;
// "" when raw does not parse.
func omnibusText(money locale.Formatter, raw, currency string) string {
	minor, _, ok := parseStorefrontMajorUnits(raw, locale.Exponent(currency))
	if !ok {
		return ""
	}
	return formatStorefrontMoney(money, minor, currency)
}
