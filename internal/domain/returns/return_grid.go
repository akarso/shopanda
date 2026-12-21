package returns

import (
	"context"
	"fmt"
)

// GridFilter selects one page of the admin returns grid (PR-1918d2).
// Order matches part of the order id; Customer part of the order's contact
// email or the account's email (case-insensitive); empty = no filter.
// Rows are newest first unless Oldest, ties by id in the same direction.
type GridFilter struct {
	Order    string
	Customer string
	Status   Status
	Oldest   bool
	Offset   int
	Limit    int
}

// GridRow is a return with the customer's email: the account's, else the
// order's contact email.
type GridRow struct {
	Return
	CustomerEmail string
}

// GridReader serves the admin returns grid.
type GridReader interface {
	ListReturnGrid(ctx context.Context, f GridFilter) ([]GridRow, error)
	CountReturnGrid(ctx context.Context, f GridFilter) (int, error)
}

// ParseGridSort reads the grid sort: "" or "-created_at" is newest first,
// "created_at" oldest first. It reports whether the order is oldest first.
func ParseGridSort(s string) (bool, error) {
	switch s {
	case "", "-created_at":
		return false, nil
	case "created_at":
		return true, nil
	}
	return false, fmt.Errorf("sort must be created_at or -created_at")
}
