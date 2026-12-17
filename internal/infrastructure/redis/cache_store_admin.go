package redis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/cache"
)

// Compile-time checks: the optional admin ports (PR-1906c2). Counting a
// prefix would need a full SCAN, so Redis does not offer PrefixCounter.
var (
	_ cache.KeyLister  = (*CacheStore)(nil)
	_ cache.TagCounter = (*CacheStore)(nil)
)

const (
	// listKeysScanCount is the SCAN COUNT hint per page.
	listKeysScanCount = 1000
	// listKeysTimeLimit bounds one ListKeys: SCAN walks the whole
	// database, so a rare prefix on a large instance stops early.
	listKeysTimeLimit = time.Second
)

// isIndexKey reports whether a logical key is one of this store's own
// index entries (tag sets, reverse tag sets, purges in flight).
func isIndexKey(logical string) bool {
	return strings.HasPrefix(logical, "tag:") || strings.HasPrefix(logical, "__keytags:") || strings.HasPrefix(logical, "__purge:")
}

// ListKeys SCANs for value keys starting with prefix under the store
// prefix. It stops past limit matches, at the end of the scan, or after
// listKeysTimeLimit; more is true unless the scan finished with at most
// limit matches. The keys found are returned in byte order.
// listKeysScanCount is only a hint: any value gives the same keys.
func (s *CacheStore) ListKeys(ctx context.Context, prefix string, limit int) ([]string, bool, error) {
	if s.prefix == "" && prefix == "" {
		return nil, false, fmt.Errorf("redis cache: list keys refused: empty key prefix would SCAN the whole Redis DB")
	}
	if limit <= 0 {
		return []string{}, false, nil
	}
	now := s.now
	if now == nil {
		now = time.Now
	}
	deadline := now().Add(listKeysTimeLimit)
	want := s.key(prefix)
	match := scanMatchLiteralPrefix(want)
	keys := []string{}
	var cursor uint64
	for {
		page, next, err := s.client.Scan(ctx, cursor, match, listKeysScanCount).Result()
		if err != nil {
			return nil, false, fmt.Errorf("redis cache: list keys %q: %w", prefix, err)
		}
		for _, full := range page {
			// MATCH plus a literal check, as DeleteByPrefix does.
			if !strings.HasPrefix(full, want) {
				continue
			}
			logical := strings.TrimPrefix(full, s.prefix)
			if isIndexKey(logical) {
				continue
			}
			keys = append(keys, logical)
		}
		sort.Strings(keys)
		if len(keys) > limit {
			return keys[:limit], true, nil
		}
		if next == 0 {
			return keys, false, nil
		}
		if !now().Before(deadline) {
			return keys, true, nil
		}
		cursor = next
	}
}

// CountTag is the size of the tag's member set. It may include keys
// that expired since they were tagged (DeleteByTag does not count
// those), so it is approximate.
func (s *CacheStore) CountTag(ctx context.Context, tag string) (int64, bool, error) {
	tag = cache.NormalizeTag(tag)
	if tag == "" {
		return 0, false, nil
	}
	n, err := s.client.SCard(ctx, s.tagKey(tag)).Result()
	if err != nil {
		return 0, false, fmt.Errorf("redis cache: count tag %q: %w", tag, err)
	}
	return n, true, nil
}
