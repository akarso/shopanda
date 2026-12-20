package tax

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Storefront tax display switches (Settings → Tax, PR-1913d). Store-scoped
// like the other tax keys.
const (
	DisplayNetPriceConfigKey  = "tax.display_net_price"
	DisplayTaxAmountConfigKey = "tax.display_tax_amount"
	DisplayTaxRateConfigKey   = "tax.display_tax_rate"
)

// DisplaySettings says what the storefront shows next to a gross price.
type DisplaySettings struct {
	NetPrice  bool // "100,00 zł net"
	TaxAmount bool // "VAT 23,00 zł"
	TaxRate   bool // "incl. 23% VAT"
}

// DefaultDisplaySettings shows the rate only.
func DefaultDisplaySettings() DisplaySettings {
	return DisplaySettings{TaxRate: true}
}

// DisplaySettingsFor reads the switches for a store: store value, then
// shop-wide, then the default. A nil cfg gives the defaults.
func DisplaySettingsFor(ctx context.Context, cfg ConfigGetter, storeID string) (DisplaySettings, error) {
	out := DefaultDisplaySettings()
	if cfg == nil {
		return out, nil
	}
	for _, sw := range []struct {
		key string
		dst *bool
	}{
		{DisplayNetPriceConfigKey, &out.NetPrice},
		{DisplayTaxAmountConfigKey, &out.TaxAmount},
		{DisplayTaxRateConfigKey, &out.TaxRate},
	} {
		v, found, err := storeBool(ctx, cfg, storeID, sw.key)
		if err != nil {
			return DisplaySettings{}, err
		}
		if found {
			*sw.dst = v
		}
	}
	return out, nil
}

// storeBool reads a store-scoped boolean: store value, then shop-wide.
func storeBool(ctx context.Context, cfg ConfigGetter, storeID, key string) (bool, bool, error) {
	keys := []string{key}
	if id := strings.TrimSpace(storeID); id != "" {
		keys = []string{"store::" + id + "::" + key, key}
	}
	for _, k := range keys {
		raw, err := cfg.Get(ctx, k)
		if err != nil {
			return false, false, fmt.Errorf("tax: read %s: %w", k, err)
		}
		if v, ok := configBool(raw); ok {
			return v, true, nil
		}
	}
	return false, false, nil
}

// ShelfAmounts is a price as the storefront shows it: gross (what the
// shopper pays), net and the VAT between them.
type ShelfAmounts struct {
	Gross shared.Money
	Net   shared.Money
	VAT   shared.Money
}

// Shelf splits an entered price at rateBps. included says the entered price
// contains VAT (tax.included). Rounding is the checkout's (Calculate), so a
// one-unit line shows exactly what checkout charges.
func Shelf(entered shared.Money, rateBps int, included bool) (ShelfAmounts, error) {
	mode := ModeFor(included)
	vat, err := Calculate(entered, TaxRate{Rate: rateBps}, mode)
	if err != nil {
		return ShelfAmounts{}, err
	}
	if included {
		net, err := entered.Sub(vat)
		if err != nil {
			return ShelfAmounts{}, err
		}
		return ShelfAmounts{Gross: entered, Net: net, VAT: vat}, nil
	}
	gross, err := entered.AddChecked(vat)
	if err != nil {
		return ShelfAmounts{}, err
	}
	return ShelfAmounts{Gross: gross, Net: entered, VAT: vat}, nil
}

// IsShelfSettingKey reports the settings that change a storefront price or
// its VAT note: prices include tax, the default class and the display
// switches (PR-1913d). A save of one purges cached product pages.
func IsShelfSettingKey(key string) bool {
	switch key {
	case PricesIncludeTaxConfigKey, DefaultClassConfigKey, DisplayNetPriceConfigKey, DisplayTaxAmountConfigKey, DisplayTaxRateConfigKey:
		return true
	}
	return false
}
