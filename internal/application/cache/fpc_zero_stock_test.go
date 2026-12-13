package cache_test

import (
	"context"
	"testing"
	"time"

	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1983: a stock change on a product shown as "hide" at zero stock can
// move it on or off listings, so listing pages are purged even with
// visibility enforcement off. Other products leave listings cached.
func TestFPCInvalidation_StockPurgesListingsForHiddenAtZero(t *testing.T) {
	ctx := context.Background()
	backend := newTagMemCache()
	listing := cacheApp.Key(cacheApp.RoutePLP, "/products", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	put := func() {
		_ = backend.SetWithTags(ctx, listing, cacheApp.PageEntry{HTML: "plp"}, time.Minute, cacheApp.ListingTag())
	}
	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).
		WithZeroStockListingPurge(func(_ context.Context, productID string) bool { return productID == "hide-me" })

	put()
	if err := sub.HandleStockUpdated(ctx, event.New(inventory.EventStockUpdated, "test", inventory.StockUpdatedData{ProductID: "plain"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[listing]; !ok {
		t.Fatal("plain product stock change must keep listings cached")
	}
	if err := sub.HandleStockUpdated(ctx, event.New(inventory.EventStockUpdated, "test", inventory.StockUpdatedData{ProductID: "hide-me"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[listing]; ok {
		t.Fatal("hidden-at-zero product stock change must purge listings")
	}
}
