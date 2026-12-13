package catalog

import (
	"context"
	"fmt"
	"strings"
)

// ConfigKeySimilarProductsEnabled is the shop switch for the similar-products
// block on the product page (PR-1979). Missing means on.
const ConfigKeySimilarProductsEnabled = "marketing.similar_products.enabled"

// ConfigKeyUpsellEnabled is the shop switch for upsells on the product page
// (PR-1980). Missing means on.
const ConfigKeyUpsellEnabled = "marketing.upsell.enabled"

// ConfigKeyCrossSellEnabled is the shop switch for cross-sells in the cart
// (PR-1980). Missing means on.
const ConfigKeyCrossSellEnabled = "marketing.cross_sell.enabled"

// recommendationSwitchKeys are the shop switches of storefront recommendation
// blocks. All are booleans, default on, and change cached product pages.
var recommendationSwitchKeys = map[string]struct{}{
	ConfigKeySimilarProductsEnabled: {},
	ConfigKeyUpsellEnabled:          {},
	ConfigKeyCrossSellEnabled:       {},
}

// IsRecommendationSwitchKey reports whether key is a recommendation switch.
func IsRecommendationSwitchKey(key string) bool {
	_, ok := recommendationSwitchKeys[key]
	return ok
}

// ConfigGetter reads one shop setting. Get returns (nil, nil) when unset.
type ConfigGetter interface {
	Get(ctx context.Context, key string) (interface{}, error)
}

// RecommendationSwitchOn reads a recommendation switch. Unset, or a nil
// config, means on.
func RecommendationSwitchOn(ctx context.Context, config ConfigGetter, key string) (bool, error) {
	if config == nil {
		return true, nil
	}
	raw, err := config.Get(ctx, key)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", key, err)
	}
	switch v := raw.(type) {
	case nil:
		return true, nil
	case bool:
		return v, nil
	case string:
		switch strings.TrimSpace(strings.ToLower(v)) {
		case "true", "1":
			return true, nil
		case "false", "0":
			return false, nil
		}
	}
	return false, fmt.Errorf("read %s: invalid boolean %v", key, raw)
}
