package search

import (
	"context"
	"fmt"
)

// Run scopes as stored: a resolved partial scope (products, categories or
// a since time) is stored as RunScopeProducts, with what was asked for in
// ScopeParams.
const (
	RunScopeAll      = "all"
	RunScopeProducts = "products"
)

// ValidRunScope reports whether s is a stored run scope.
func ValidRunScope(s string) bool {
	return s == RunScopeAll || s == RunScopeProducts
}

// ValidRunStatus reports whether s is a run status.
func ValidRunStatus(s RunStatus) bool {
	switch s {
	case RunStatusProcessing, RunStatusCompleted, RunStatusFailed:
		return true
	}
	return false
}

// RunGridSort is a sortable column of the reindex run history grid
// (PR-1918g2).
type RunGridSort string

const (
	RunSortStartedAt  RunGridSort = "started_at"
	RunSortFinishedAt RunGridSort = "finished_at"
	RunSortStatus     RunGridSort = "status"
)

// ParseRunGridSort reads "column" or "-column" (descending); "" is the
// most recently started first.
func ParseRunGridSort(s string) (RunGridSort, bool, error) {
	if s == "" {
		return RunSortStartedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch RunGridSort(s) {
	case RunSortStartedAt, RunSortFinishedAt, RunSortStatus:
		return RunGridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be started_at, finished_at or status (prefix - for descending)")
}

// RunGridFilter selects runs for the history grid. ID keeps the runs whose
// id contains it; Scope and Status are exact. An empty Sort is the most
// recently started first and Desc is then ignored; other sorts break ties
// by id in the same direction. A run still processing has no finished
// time: it sorts after the finished ones ascending, first descending.
type RunGridFilter struct {
	ID     string
	Scope  string
	Status RunStatus
	Sort   RunGridSort
	Desc   bool
	Limit  int
	Offset int
}

// RunGridReader serves the run history grid; *postgres.SearchIndexRunRepo
// implements it.
type RunGridReader interface {
	ListRunGrid(ctx context.Context, f RunGridFilter) ([]Run, error)
	CountRunGrid(ctx context.Context, f RunGridFilter) (int, error)
}
