package cms

import (
	"context"
	"fmt"
)

// GridSort is a sortable column of the admin pages grid (PR-1918f).
type GridSort string

const (
	SortUpdatedAt GridSort = "updated_at"
	SortTitle     GridSort = "title"
)

// ParseGridSort reads "column" or "-column" (descending); "" is the most
// recently updated first.
func ParseGridSort(s string) (GridSort, bool, error) {
	if s == "" {
		return SortUpdatedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch GridSort(s) {
	case SortUpdatedAt, SortTitle:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be updated_at or title (prefix - for descending)")
}

// GridFilter selects one page of the admin pages grid. Title and Slug match
// part of the field (case-insensitive); Active nil = both. Rows are ordered
// by Sort (Desc reverses it; title ignores case), then by id in the same
// direction.
type GridFilter struct {
	Title  string
	Slug   string
	Active *bool
	Sort   GridSort
	Desc   bool
	Offset int
	Limit  int
}

// GridReader serves the admin pages grid.
type GridReader interface {
	ListPageGrid(ctx context.Context, f GridFilter) ([]*Page, error)
	CountPageGrid(ctx context.Context, f GridFilter) (int, error)
}

// MaxActiveBatch caps one batch publish or unpublish.
const MaxActiveBatch = 500

// BatchRowError names a page a batch refused.
type BatchRowError struct {
	PageID  string
	Message string
}

// BatchRefusedError is returned when one or more pages cannot be changed.
// Nothing was written.
type BatchRefusedError struct {
	Rows []BatchRowError
}

func (e *BatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 page could not be changed; nothing was changed"
	}
	return fmt.Sprintf("%d pages could not be changed; nothing was changed", len(e.Rows))
}

// ActiveWriter sets the active flag on many pages in one transaction, all
// or nothing; unknown pages are refused with *BatchRefusedError. It returns
// the pages it changed, as stored, in the order of ids; a page already in
// that state is left as it is and is not returned.
type ActiveWriter interface {
	SetPagesActive(ctx context.Context, ids []string, active bool) ([]*Page, error)
}
