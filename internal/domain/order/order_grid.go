package order

import (
	"context"
	"fmt"
)

// GridSort is a sortable column of the admin order grid (PR-1918d).
type GridSort string

const (
	SortCreatedAt GridSort = "created_at"
	SortTotal     GridSort = "total"
	SortStatus    GridSort = "status"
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
	case SortCreatedAt, SortTotal, SortStatus:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be created_at, total or status (prefix - for descending)")
}

// GridFilter selects one page of the admin order grid. Order matches part
// of the order id; Customer part of the contact email, the account's email
// or the account's full name (case-insensitive); empty = no filter.
// PaymentStatus keeps orders whose payment has that status. Rows are
// ordered by Sort (Desc reverses it), then by id in the same direction.
// Total is the grand total in minor units (currencies are not converted).
type GridFilter struct {
	Order         string
	Customer      string
	Status        OrderStatus
	PaymentStatus string
	Sort          GridSort
	Desc          bool
	Offset        int
	Limit         int
}

// GridRow is one order (with its items) and what the grid shows beside it:
// the account's name and email, and the payment status ("" when the order
// has no payment).
type GridRow struct {
	Order
	CustomerName  string
	CustomerEmail string
	PaymentStatus string
}

// GridReader lists the admin order grid and counts the rows the same
// filter matches.
type GridReader interface {
	ListOrderGrid(ctx context.Context, f GridFilter) ([]GridRow, error)
	CountOrderGrid(ctx context.Context, f GridFilter) (int, error)
}
