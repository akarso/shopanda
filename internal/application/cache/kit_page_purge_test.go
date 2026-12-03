package cache_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/domain/cache"
)

type recordingCache struct {
	tagErrs    map[string]error
	prefixErrs map[string]error
	tags       []string
	prefixes   []string
}

func (c *recordingCache) Get(string, any) (bool, error)                    { return false, nil }
func (c *recordingCache) Set(string, any, time.Duration) error             { return nil }
func (c *recordingCache) Incr(string, int64, time.Duration) (int64, error) { return 0, nil }
func (c *recordingCache) CompareAndSubtract(string, int64) (int64, error)  { return 0, nil }
func (c *recordingCache) Delete(string) error                              { return nil }
func (c *recordingCache) DeleteByPrefix(_ context.Context, prefix string) error {
	c.prefixes = append(c.prefixes, prefix)
	if err := c.prefixErrs[prefix]; err != nil {
		return err
	}
	return nil
}
func (c *recordingCache) DeleteByTag(_ context.Context, tag string) (int64, error) {
	c.tags = append(c.tags, tag)
	if err := c.tagErrs[tag]; err != nil {
		return 0, err
	}
	return 1, nil
}
func (c *recordingCache) SetWithTags(context.Context, string, any, time.Duration, ...string) error {
	return nil
}
func (c *recordingCache) FlushAll(context.Context) (int64, error) { return 0, nil }
func (c *recordingCache) Stats(context.Context) (cache.Stats, error) {
	return cache.Stats{}, nil
}

func TestPurgeKitPages_DeletesProductPageBeforeListing(t *testing.T) {
	c := &recordingCache{tagErrs: map[string]error{
		cacheApp.ListingTag(): errors.New("listing down"),
	}}
	got, err := cacheApp.PurgeKitPages(context.Background(), c, []string{" kit-1 ", "kit-1", "kit-2"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Listing == nil || !strings.Contains(got.Listing.Error(), "listing") {
		t.Fatalf("listing = %v, want listing failure", got.Listing)
	}
	if got.Purged != 2 {
		t.Fatalf("Purged = %d, want 2", got.Purged)
	}
	if len(c.tags) != 3 || c.tags[0] != cacheApp.ProductTag("kit-1") || c.tags[1] != cacheApp.ProductTag("kit-2") || c.tags[2] != cacheApp.ListingTag() {
		t.Fatalf("tags = %v", c.tags)
	}
	if len(c.prefixes) != 2 || c.prefixes[0] != cacheApp.ProductKeyPrefix("kit-1") || c.prefixes[1] != cacheApp.ProductKeyPrefix("kit-2") {
		t.Fatalf("prefixes = %v", c.prefixes)
	}
}

func TestPurgeKitPages_EmptyIDsSkipListing(t *testing.T) {
	c := &recordingCache{}
	got, err := cacheApp.PurgeKitPages(context.Background(), c, []string{"", " "})
	if err != nil {
		t.Fatal(err)
	}
	if got.Purged != 0 || got.Listing != nil {
		t.Fatalf("got = %+v, want nothing purged", got)
	}
	if len(c.tags) != 0 || len(c.prefixes) != 0 {
		t.Fatalf("tags=%v prefixes=%v, want no deletes", c.tags, c.prefixes)
	}
}
