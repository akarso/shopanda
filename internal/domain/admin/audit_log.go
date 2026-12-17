package admin

import (
	"context"
	"time"
)

// AuditLogRecord is a persisted admin audit event.
type AuditLogRecord struct {
	ID           string
	CreatedAt    time.Time
	AdminID      string
	Action       string
	ResourceType string
	ResourceID   string
	Result       string
	ErrorMessage string
	StoreID      string
	Language     string
	Currency     string
	Metadata     map[string]interface{}
}

// AuditLogFilter selects audit log rows for admin listing.
type AuditLogFilter struct {
	Action       string
	ResourceType string
	ResourceID   string
	From         *time.Time
	To           *time.Time
	// ActionSearch keeps entries whose action code contains it, or whose
	// code is one of ActionCodes (the codes whose name matched; PR-1918i2).
	ActionSearch string
	ActionCodes  []string
	// Resource keeps entries whose resource id is it, or whose resource
	// (of a type in NamedResourceTypes) has a name containing it.
	Resource string
	// Admin keeps entries whose admin id, or that admin's email or name,
	// contains it, case ignored (PR-1918i).
	Admin string
	// Result keeps one result (AuditResultSuccess or AuditResultError).
	Result string
	// ExcludeReads leaves out views (IsViewAction).
	ExcludeReads bool
	// Sort and Desc order the list; Sort "" is newest first.
	Sort   AuditSort
	Desc   bool
	Offset int
	Limit  int
}

// AuditLogRepository persists and queries admin audit entries.
type AuditLogRepository interface {
	Insert(ctx context.Context, record AuditLogRecord) error
	List(ctx context.Context, filter AuditLogFilter) ([]AuditLogRecord, error)
	// DeleteBefore removes rows with created_at strictly before cutoff.
	DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error)
}
