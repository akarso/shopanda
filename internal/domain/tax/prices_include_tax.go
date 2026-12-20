package tax

import (
	"context"
	"fmt"
	"strings"
)

// PricesIncludeTaxConfigKey says whether entered prices already contain
// VAT (Settings → Tax, "Prices include tax"). Store-scoped: a store override
// is stored under "store::<id>::tax.included".
const PricesIncludeTaxConfigKey = "tax.included"

// PricesIncludeTax reports whether a store's prices contain VAT (PR-1913g):
// the store value, else the shop-wide value, else true (EU consumer prices
// are entered gross; migration 159 stored false for every store that
// existed before the setting was read). A nil cfg means no settings source
// and keeps the exclusive behaviour.
func PricesIncludeTax(ctx context.Context, cfg ConfigGetter, storeID string) (bool, error) {
	if cfg == nil {
		return false, nil
	}
	keys := []string{PricesIncludeTaxConfigKey}
	if id := strings.TrimSpace(storeID); id != "" {
		keys = []string{"store::" + id + "::" + PricesIncludeTaxConfigKey, PricesIncludeTaxConfigKey}
	}
	for _, key := range keys {
		raw, err := cfg.Get(ctx, key)
		if err != nil {
			return false, fmt.Errorf("tax included: read %s: %w", key, err)
		}
		if v, ok := configBool(raw); ok {
			return v, nil
		}
	}
	return true, nil
}

// ModeFor returns the pricing tax mode for a "prices include tax" value.
func ModeFor(included bool) TaxMode {
	if included {
		return ModeInclusive
	}
	return ModeExclusive
}

// configBool reads a stored boolean (JSON bool, or a "true"/"false" string
// from older writes). Anything else is treated as unset.
func configBool(raw interface{}) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	}
	return false, false
}
