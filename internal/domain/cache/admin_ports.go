package cache

import "context"

// The ports below are optional (PR-1906c2): a backend that implements one
// lets the admin cache screen search stored keys or say how much a clear
// removes. A backend without them still works; the screen falls back to
// typing the key and an unknown count.

// KeyLister lists stored, unexpired value keys that start with prefix
// (a literal: no wildcards), in byte order, at most limit of them. more
// is true when there may be further matches (the limit was reached, or
// the backend stopped looking early). Index entries a backend keeps for
// tags are not listed.
type KeyLister interface {
	ListKeys(ctx context.Context, prefix string, limit int) (keys []string, more bool, err error)
}

// TagCounter counts the value keys DeleteByTag(tag) would remove.
// approximate is true when the count may include entries that already
// expired.
type TagCounter interface {
	CountTag(ctx context.Context, tag string) (n int64, approximate bool, err error)
}

// PrefixCounter counts the value keys DeleteByPrefix(prefix) would
// remove, up to limit: n == limit means limit or more.
type PrefixCounter interface {
	CountPrefix(ctx context.Context, prefix string, limit int64) (n int64, err error)
}
