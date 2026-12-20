package promotion

import (
	"context"
	"fmt"
	"time"
)

// GridSort is a sortable column of the admin promotions grid (PR-1918e).
type GridSort string

const (
	SortCreatedAt GridSort = "created_at"
	SortName      GridSort = "name"
	SortStartAt   GridSort = "start_at"
	SortEndAt     GridSort = "end_at"
)

// ParseGridSort reads "column" or "-column" (descending); "" is newest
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
	case SortCreatedAt, SortName, SortStartAt, SortEndAt:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be created_at, name, start_at or end_at (prefix - for descending)")
}

// Window is where a promotion's start/end window stands at a moment,
// whatever its Active flag.
type Window string

const (
	// WindowCurrent: started (or no start) and not ended (or no end), as
	// IsEligible counts it.
	WindowCurrent Window = "current"
	// WindowScheduled: starts later.
	WindowScheduled Window = "scheduled"
	// WindowExpired: ended.
	WindowExpired Window = "expired"
)

// IsValid reports whether w is a known window.
func (w Window) IsValid() bool {
	return w == WindowCurrent || w == WindowScheduled || w == WindowExpired
}

// GridFilter selects one page of the admin promotions grid. Name matches
// part of the name (case-insensitive); Active nil = both; Window "" = any,
// judged at Now. Rows are ordered by Sort (Desc reverses it), then by id in
// the same direction. A missing start sorts as the earliest, a missing end
// as the latest.
type GridFilter struct {
	Name   string
	Active *bool
	Window Window
	Now    time.Time
	Sort   GridSort
	Desc   bool
	Offset int
	Limit  int
}

// GridReader serves the admin promotions grid.
type GridReader interface {
	ListPromotionGrid(ctx context.Context, f GridFilter) ([]Promotion, error)
	CountPromotionGrid(ctx context.Context, f GridFilter) (int, error)
}

// MaxActiveBatch caps one batch activate or deactivate.
const MaxActiveBatch = 500

// BatchRowError names a promotion a batch refused.
type BatchRowError struct {
	PromotionID string
	Message     string
}

// BatchRefusedError is returned when one or more promotions cannot be
// changed. Nothing was written.
type BatchRefusedError struct {
	Rows []BatchRowError
}

func (e *BatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 promotion could not be changed; nothing was changed"
	}
	return fmt.Sprintf("%d promotions could not be changed; nothing was changed", len(e.Rows))
}

// ActiveWriter sets Active on many promotions in one transaction, all or
// nothing; unknown promotions are refused with *BatchRefusedError. A
// promotion already in that state is left as it is and is not an error.
type ActiveWriter interface {
	SetPromotionsActive(ctx context.Context, ids []string, active bool) error
}
