package postgres

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/cache"
)

// Compile-time checks: the optional admin ports (PR-1906c2).
var (
	_ cache.KeyLister     = (*CacheStore)(nil)
	_ cache.TagCounter    = (*CacheStore)(nil)
	_ cache.PrefixCounter = (*CacheStore)(nil)
)

// listKeysSQL reads idx_cache_key_pattern in its own (byte) order: a
// plain ORDER BY key would sort in the column's collation.
const listKeysSQL = `SELECT key FROM cache
		 WHERE key LIKE $1 ESCAPE '\' AND (expires_at IS NULL OR expires_at > now())
		 ORDER BY key USING ~<~ LIMIT $2`

// ListKeys returns unexpired keys starting with prefix in byte order,
// through idx_cache_key_pattern.
func (s *CacheStore) ListKeys(ctx context.Context, prefix string, limit int) ([]string, bool, error) {
	if limit <= 0 {
		return []string{}, false, nil
	}
	rows, err := s.db.QueryContext(ctx, listKeysSQL, escapeLike(prefix)+"%", limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("cache_store: list keys %q: %w", prefix, err)
	}
	defer rows.Close()
	keys := []string{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, false, fmt.Errorf("cache_store: list keys scan: %w", err)
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("cache_store: list keys rows: %w", err)
	}
	if len(keys) > limit {
		return keys[:limit], true, nil
	}
	return keys, false, nil
}

// CountTag counts the cache rows tagged tag: the number DeleteByTag
// reports (expired rows not swept yet included, as DeleteByTag deletes
// them too).
func (s *CacheStore) CountTag(ctx context.Context, tag string) (int64, bool, error) {
	tag = cache.NormalizeTag(tag)
	if tag == "" {
		return 0, false, nil
	}
	var n int64
	err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM cache_tags t JOIN cache c ON c.key = t.key WHERE t.tag = $1`, tag,
	).Scan(&n)
	if err != nil {
		return 0, false, fmt.Errorf("cache_store: count tag %q: %w", tag, err)
	}
	return n, false, nil
}

// CountPrefix counts the rows DeleteByPrefix(prefix) would delete, up to
// limit.
func (s *CacheStore) CountPrefix(ctx context.Context, prefix string, limit int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM (SELECT 1 FROM cache WHERE key LIKE $1 ESCAPE '\' LIMIT $2) AS m`,
		escapeLike(prefix)+"%", limit,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("cache_store: count prefix %q: %w", prefix, err)
	}
	return n, nil
}
