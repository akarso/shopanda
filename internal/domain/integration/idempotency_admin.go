package integration

import (
	"context"
	"errors"
	"time"
)

// IdempotencyAdminRecord is a read model for inbound integration idempotency admin APIs.
type IdempotencyAdminRecord struct {
	PluginSlug     string
	IdempotencyKey string
	Method         string
	Path           string
	RequestHash    string
	StatusCode     int
	ResponseBody   []byte
	Completed      bool
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

// IdempotencyListFilter selects inbound idempotency rows for admin listing.
type IdempotencyListFilter struct {
	PluginSlug string
	Completed  *bool
	// Key keeps records whose key contains it, case ignored (PR-1918g3).
	Key string
	// Ascending lists oldest first; the default is newest first. Ties go
	// by plugin and key in the same direction.
	Ascending bool
	Offset    int
	Limit     int
}

// MaxIdempotencyKeyLen is the longest stored key, so the longest key
// filter.
const MaxIdempotencyKeyLen = 255

// ParseIdempotencySort reads the list sort: created_at (oldest first) or
// -created_at; "" is newest first.
func ParseIdempotencySort(raw string) (ascending bool, err error) {
	switch raw {
	case "", "-created_at":
		return false, nil
	case "created_at":
		return true, nil
	}
	return false, errors.New("sort must be created_at (prefix - for descending)")
}

// IdempotencyAdminRepository queries persisted inbound idempotency keys for admin inspection.
type IdempotencyAdminRepository interface {
	List(ctx context.Context, filter IdempotencyListFilter) ([]IdempotencyAdminRecord, error)
	Get(ctx context.Context, pluginSlug, key string) (*IdempotencyAdminRecord, error)
}
