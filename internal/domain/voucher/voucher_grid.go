package voucher

import (
	"context"
	"fmt"
)

// GridSort is a sortable column of the admin vouchers grid (PR-1918e3).
type GridSort string

const (
	SortIssuedAt GridSort = "issued_at"
	// SortBalance is the redemptions left: max_redemptions - redeemed_count,
	// 0 for a void voucher.
	SortBalance GridSort = "balance"
)

// ParseGridSort reads "column" or "-column" (descending); "" is newest
// first.
func ParseGridSort(s string) (GridSort, bool, error) {
	if s == "" {
		return SortIssuedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch GridSort(s) {
	case SortIssuedAt, SortBalance:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be issued_at or balance (prefix - for descending)")
}

// IsGridStatus reports whether s is a derived status the grid filters on.
func IsGridStatus(s string) bool {
	switch s {
	case StatusIssued, StatusPartiallyRedeemed, StatusRedeemed, StatusVoid:
		return true
	}
	return false
}

// GridFilter selects one page of the admin vouchers grid. Code matches part
// of the code after NormalizeCode (so dashes and case do not matter); Email part of the order's contact email or the
// linked customer's email, case-insensitive; Status ""
// = any. Rows are ordered by Sort (Desc reverses it); the balance sort
// breaks ties by issued_at, and every sort ends with id, all in the same
// direction.
type GridFilter struct {
	Code   string
	Email  string
	Status string
	Sort   GridSort
	Desc   bool
	Offset int
	Limit  int
}

// GridRow is a voucher with its buyer's email: the linked customer's,
// else the order's contact email ("" when none).
type GridRow struct {
	Voucher
	Email string
}

// GridReader serves the admin vouchers grid.
type GridReader interface {
	ListVoucherGrid(ctx context.Context, f GridFilter) ([]GridRow, error)
	CountVoucherGrid(ctx context.Context, f GridFilter) (int, error)
}
