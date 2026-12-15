package pricing

import (
	"context"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/locale"
	domain "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/store"
)

// TimeZoneFunc returns the time zone of the date, weekday and time of day
// promotion conditions for the cart's store ("" = no store: the shop).
type TimeZoneFunc func(ctx context.Context, storeID string) (*time.Location, error)

// ConfigGetter reads one shop setting.
type ConfigGetter interface {
	Get(ctx context.Context, key string) (interface{}, error)
}

// PromotionTimeZone resolves the regional time zone of the cart's store
// (PR-2210, Q3): the store's locale.time_zone, the shop's, then the Phase 21
// marketing.promotions.time_zone, then Europe/Warsaw.
func PromotionTimeZone(config ConfigGetter) TimeZoneFunc {
	return func(ctx context.Context, storeID string) (*time.Location, error) {
		loc, err := locale.ResolveTimeZone(ctx, config, storeID)
		if err != nil {
			return nil, fmt.Errorf("promotion time zone: %w", err)
		}
		return loc, nil
	}
}

func (f TimeZoneFunc) location(ctx context.Context, pctx *domain.PricingContext) (*time.Location, error) {
	if f == nil {
		return time.UTC, nil
	}
	return f(ctx, pricingStoreID(ctx, pctx))
}

// pricingStoreID is the store of the cart being priced: the request store,
// else the store_id the caller put in Meta (workers have no request store).
func pricingStoreID(ctx context.Context, pctx *domain.PricingContext) string {
	if st := store.FromContext(ctx); st != nil && st.ID != "" {
		return st.ID
	}
	id, _ := pctx.Meta["store_id"].(string)
	return id
}
