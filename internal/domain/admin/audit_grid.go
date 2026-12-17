package admin

import (
	"context"
	"errors"
	"strings"
)

// The audit log grid (PR-1918i).

// Audit results as stored.
const (
	AuditResultSuccess = "success"
	AuditResultError   = "error"
)

// AuditSort is a sort key of the audit log list.
type AuditSort string

// Audit log sort keys. Ties go newest first, then by id.
const (
	AuditSortCreatedAt AuditSort = "created_at"
	AuditSortAction    AuditSort = "action"
	AuditSortAdmin     AuditSort = "admin" // by the admin's email, else the stored id
	AuditSortResult    AuditSort = "result"
)

// ParseAuditSort reads a sort: a key, prefix - for descending. "" is
// newest first.
func ParseAuditSort(raw string) (AuditSort, bool, error) {
	if raw == "" {
		return AuditSortCreatedAt, true, nil
	}
	desc := strings.HasPrefix(raw, "-")
	switch s := AuditSort(strings.TrimPrefix(raw, "-")); s {
	case AuditSortCreatedAt, AuditSortAction, AuditSortAdmin, AuditSortResult:
		return s, desc, nil
	}
	return "", false, errors.New("sort must be created_at, action, admin or result (prefix - for descending)")
}

// ViewActionSuffixes end the actions that only look at data (product.read,
// order.list, cache.stats, …). Hide views leaves them out; exports stay,
// because data leaves the shop.
var ViewActionSuffixes = []string{"read", "list", "get", "stats"}

// IsViewAction reports whether an action only looks at data.
func IsViewAction(action string) bool {
	i := strings.LastIndexByte(action, '.')
	if i < 0 {
		return false
	}
	suffix := action[i+1:]
	for _, v := range ViewActionSuffixes {
		if suffix == v {
			return true
		}
	}
	return false
}

// AdminName is how an admin is shown in the log.
type AdminName struct {
	Name  string
	Email string
}

// AuditFacets are the values the grid selects offer.
type AuditFacets struct {
	Actions       []string
	ResourceTypes []string
}

// ResourceRef names one object an entry is about.
type ResourceRef struct {
	Type string
	ID   string
}

// LinkedResourceTypes are the resource types the grid can link to an admin
// page (PR-1918i2): the reader says whether each object still exists, with
// its name for the types in NamedResourceTypes.
var LinkedResourceTypes = []string{"product", "category", "order", "page", "promotion", "coupon", "content_block", "return", "customer", "job"}

// NamedResourceTypes have a name to show and to search by. Customers have
// none here: the log does not show or search shoppers' names.
var NamedResourceTypes = []string{"product", "category", "page", "promotion", "coupon", "content_block"}

// AuditLogGridReader serves the grid beyond List: the total, the select
// values and the admins' names (joined when read, not stored).
type AuditLogGridReader interface {
	CountAuditLog(ctx context.Context, filter AuditLogFilter) (int, error)
	ListAuditFacets(ctx context.Context, limit int) (AuditFacets, error)
	// AdminNames returns the names of the given admin ids; ids that are
	// not a known account are left out.
	AdminNames(ctx context.Context, ids []string) (map[string]AdminName, error)
	// ResourceNames returns the objects that still exist, with their name
	// ("" for a type without one); other types and missing objects are
	// left out.
	ResourceNames(ctx context.Context, refs []ResourceRef) (map[ResourceRef]string, error)
}
