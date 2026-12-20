package jobs

import (
	"context"
	"fmt"
)

// GridSort is a sortable column of the admin jobs grid (PR-1918g).
type GridSort string

const (
	SortCreatedAt GridSort = "created_at"
	SortRunAt     GridSort = "run_at"
	SortID        GridSort = "id"
	SortType      GridSort = "type"
	SortStatus    GridSort = "status"
	SortAttempts  GridSort = "attempts"
)

// ParseGridSort reads "column" or "-column" (descending); "" is the newest
// first.
func ParseGridSort(s string) (GridSort, bool, error) {
	if s == "" {
		return SortCreatedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch GridSort(s) {
	case SortCreatedAt, SortRunAt, SortID, SortType, SortStatus, SortAttempts:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be id, type, status, attempts, run_at or created_at (prefix - for descending)")
}

// ValidStatus reports whether s is one of the job statuses.
func ValidStatus(s Status) bool {
	switch s {
	case StatusPending, StatusProcessing, StatusDone, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// MaxRetryBatch caps one batch retry.
const MaxRetryBatch = 500

// MaxJobTypesListed caps the job types the grid's Type select offers.
const MaxJobTypesListed = 200

// BatchRowError names a job a batch retry refused.
type BatchRowError struct {
	JobID   string
	Message string
}

// BatchRefusedError is returned when one or more jobs in a batch retry are
// missing or not failed. Nothing was changed.
type BatchRefusedError struct {
	Rows []BatchRowError
}

func (e *BatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 job could not be retried; nothing was changed"
	}
	return fmt.Sprintf("%d jobs could not be retried; nothing was changed", len(e.Rows))
}

// GridAdmin is the jobs grid's extra port (PR-1918g), Postgres-queue-only
// like Reader and Admin. It is separate from them so the wrappers and
// stubs that implement those need nothing new.
type GridAdmin interface {
	// ListTypes returns up to limit distinct job types, in order.
	ListTypes(ctx context.Context, limit int) ([]string, error)

	// RetryMany moves the failed jobs with these ids (canonical UUIDs,
	// each once) back to pending, as Retry does, all or nothing: a missing
	// job or one that is not failed returns *BatchRefusedError naming each
	// one, and nothing changes.
	RetryMany(ctx context.Context, ids []string) error
}
