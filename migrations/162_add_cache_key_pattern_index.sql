-- PR-1906c2: prefix search over cache keys (admin key lookup, prefix
-- counts and DeleteByPrefix). The primary key's default collation cannot
-- serve LIKE 'prefix%'; text_pattern_ops can, and its order is byte order.
CREATE INDEX IF NOT EXISTS idx_cache_key_pattern ON cache (key text_pattern_ops);
