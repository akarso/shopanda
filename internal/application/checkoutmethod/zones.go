package checkoutmethod

import (
	"context"
	"sync"

	"github.com/akarso/shopanda/internal/domain/shipping"
)

type zoneCacheKey struct{}

type zoneSnapshot struct {
	once  sync.Once
	zones []shipping.Zone
	err   error
}

// WithZoneSnapshot shares one zone read (including failures) across the checkout request.
// Keep the snapshot within the request; background work must load its own zones.
func WithZoneSnapshot(ctx context.Context) context.Context {
	if _, ok := ctx.Value(zoneCacheKey{}).(*zoneSnapshot); ok {
		return ctx
	}
	return context.WithValue(ctx, zoneCacheKey{}, &zoneSnapshot{})
}

func LoadZones(ctx context.Context, repo zoneLister) ([]shipping.Zone, error) {
	snapshot, ok := ctx.Value(zoneCacheKey{}).(*zoneSnapshot)
	if !ok {
		return repo.ListZones(ctx)
	}
	snapshot.once.Do(func() { snapshot.zones, snapshot.err = repo.ListZones(ctx) })
	return snapshot.zones, snapshot.err
}
