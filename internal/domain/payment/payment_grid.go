package payment

import (
	"context"
	"fmt"
)

// GridSort is a sortable column of the admin transactions grid
// (PR-1918d3).
type GridSort string

const (
	SortCreatedAt GridSort = "created_at"
	SortAmount    GridSort = "amount"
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
	case SortCreatedAt, SortAmount:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be created_at or amount (prefix - for descending)")
}

// GridFilter selects one page of the admin transactions grid. Order
// matches part of the order id, ProviderRef part of the provider
// reference, Method part of the method code (case-insensitive); empty = no
// filter. Rows are ordered by Sort (Desc reverses it), then by created_at
// and id in the same direction. Amounts are compared in minor units
// (currencies are not converted).
type GridFilter struct {
	Order       string
	ProviderRef string
	Method      string
	Status      PaymentStatus
	Sort        GridSort
	Desc        bool
	Offset      int
	Limit       int
}

// GridReader serves the admin transactions grid.
type GridReader interface {
	ListPaymentGrid(ctx context.Context, f GridFilter) ([]Payment, error)
	CountPaymentGrid(ctx context.Context, f GridFilter) (int, error)
}
