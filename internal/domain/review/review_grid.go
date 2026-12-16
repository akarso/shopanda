package review

import (
	"context"
	"fmt"
)

// MaxModerationBatch is the most reviews one batch approve or reject may
// name (PR-1918c).
const MaxModerationBatch = 500

// GridSort is a sortable column of the admin review grid.
type GridSort string

const (
	SortCreatedAt GridSort = "created_at"
	SortRating    GridSort = "rating"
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
	case SortCreatedAt, SortRating:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be created_at or rating (prefix - for descending)")
}

// GridFilter selects one page of the admin review grid. ProductID keeps
// one product; Product matches the product name and Author the author's
// full name (and email when AuthorEmail is set), as case-insensitive
// substrings; empty = no filter. Rating 0 = any. Rows are ordered by Sort
// (Desc reverses it), then by id in the same direction.
type GridFilter struct {
	ProductID   string
	Product     string
	Author      string
	AuthorEmail bool
	Status      Status
	Rating      int
	Sort        GridSort
	Desc        bool
	Offset      int
	Limit       int
}

// GridRow is one review with its product and author for the admin.
type GridRow struct {
	Review
	ProductName string
	AuthorName  string
	AuthorEmail string
}

// GridReader lists the admin review grid and counts the rows the same
// filter matches.
type GridReader interface {
	ListReviewGrid(ctx context.Context, f GridFilter) ([]GridRow, error)
	CountReviewGrid(ctx context.Context, f GridFilter) (int, error)
}

// Moderation is a batch action: approve or reject.
type Moderation string

const (
	ModerationApprove Moderation = "approve"
	ModerationReject  Moderation = "reject"
)

// ModerationRowError names a review a batch refused.
type ModerationRowError struct {
	ReviewID string
	Message  string
}

// ModerationRefusedError is returned when one or more reviews cannot be
// moderated. Nothing was written.
type ModerationRefusedError struct {
	Rows []ModerationRowError
}

func (e *ModerationRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 review could not be moderated; nothing was changed"
	}
	return fmt.Sprintf("%d reviews could not be moderated; nothing was changed", len(e.Rows))
}

// ModerationWriter applies one batch in one transaction, all or nothing:
// each review goes through Approve or Reject (so only pending reviews
// move), and unknown or already moderated reviews are refused with
// *ModerationRefusedError.
type ModerationWriter interface {
	ModerateReviews(ctx context.Context, ids []string, action Moderation) error
}
