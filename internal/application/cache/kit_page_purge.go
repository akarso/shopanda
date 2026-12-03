package cache

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/cache"
)

// KitPagePurge is how far a kit-page purge got. Purged counts kit ids whose
// product tag and product-cache prefix were both deleted. Listing is set
// only after those deletes, when the shared listing shell could not be dropped.
type KitPagePurge struct {
	Purged  int
	Listing error
}

// PurgeKitPages drops the cached product page and product-cache prefix for
// each kit id, then the listing shell once. A listing delete failure leaves
// Listing set and a nil error: the kit pages are already gone.
func PurgeKitPages(ctx context.Context, c cache.Cache, productIDs []string) (KitPagePurge, error) {
	if c == nil {
		return KitPagePurge{}, fmt.Errorf("cache: kit page purge: cache is not configured")
	}
	var out KitPagePurge
	seen := make(map[string]struct{}, len(productIDs))
	for _, id := range productIDs {
		if err := ctx.Err(); err != nil {
			return out, fmt.Errorf("cache: kit page purge: %w", err)
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if _, err := c.DeleteByTag(ctx, ProductTag(id)); err != nil {
			return out, fmt.Errorf("cache: kit page purge: product tag %s: %w", id, err)
		}
		if err := c.DeleteByPrefix(ctx, ProductKeyPrefix(id)); err != nil {
			return out, fmt.Errorf("cache: kit page purge: product prefix %s: %w", id, err)
		}
		out.Purged++
	}
	if out.Purged == 0 {
		return out, nil
	}
	if _, err := c.DeleteByTag(ctx, ListingTag()); err != nil {
		out.Listing = fmt.Errorf("cache: kit page purge: listing: %w", err)
	}
	return out, nil
}
