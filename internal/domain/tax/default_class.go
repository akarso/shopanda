package tax

import (
	"context"
	"fmt"
	"strings"
)

// DefaultClassConfigKey is the class a product gets when nothing more
// specific applies (Settings → Tax). Store-scoped: a store override is stored
// under "store::<id>::tax.default_class".
const DefaultClassConfigKey = "tax.default_class"

// ConfigGetter reads one config key (Postgres config repo or a test double).
type ConfigGetter interface {
	Get(ctx context.Context, key string) (interface{}, error)
}

// DefaultClass returns the store's default tax class: the store override,
// else the shop-wide value, else standard. A stored value that is not a known
// class (for example free text saved before the setting became a select) is
// treated as standard, never as a class without rates.
func DefaultClass(ctx context.Context, cfg ConfigGetter, storeID string) (string, error) {
	if cfg == nil {
		return TaxClassStandard, nil
	}
	keys := []string{DefaultClassConfigKey}
	if id := strings.TrimSpace(storeID); id != "" {
		keys = []string{"store::" + id + "::" + DefaultClassConfigKey, DefaultClassConfigKey}
	}
	for _, key := range keys {
		raw, err := cfg.Get(ctx, key)
		if err != nil {
			return "", fmt.Errorf("tax default class: read %s: %w", key, err)
		}
		s, ok := raw.(string)
		if !ok {
			if raw != nil {
				return TaxClassStandard, nil
			}
			continue
		}
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		if IsKnownClass(s) {
			return s, nil
		}
		return TaxClassStandard, nil
	}
	return TaxClassStandard, nil
}
