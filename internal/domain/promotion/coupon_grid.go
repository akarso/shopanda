package promotion

import (
	"context"
	"fmt"
)

// CouponGridSort is a sortable column of the admin coupons grid
// (PR-1918e2).
type CouponGridSort string

const (
	CouponSortCreatedAt CouponGridSort = "created_at"
	CouponSortUses      CouponGridSort = "usage_count"
)

// ParseCouponGridSort reads "column" or "-column" (descending); "" is
// newest first.
func ParseCouponGridSort(s string) (CouponGridSort, bool, error) {
	if s == "" {
		return CouponSortCreatedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch CouponGridSort(s) {
	case CouponSortCreatedAt, CouponSortUses:
		return CouponGridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be created_at or usage_count (prefix - for descending)")
}

// CouponGridFilter selects one page of the admin coupons grid. Code
// matches part of the code (case-insensitive); Active nil = both. Rows are
// ordered by Sort (Desc reverses it); the uses sort breaks ties by
// created_at, and every sort ends with id, all in the same direction.
type CouponGridFilter struct {
	Code   string
	Active *bool
	Sort   CouponGridSort
	Desc   bool
	Offset int
	Limit  int
}

// CouponGridRow is a coupon with its promotion's name ("" when the
// promotion is gone).
type CouponGridRow struct {
	Coupon
	PromotionName string
}

// CouponGridReader serves the admin coupons grid.
type CouponGridReader interface {
	ListCouponGrid(ctx context.Context, f CouponGridFilter) ([]CouponGridRow, error)
	CountCouponGrid(ctx context.Context, f CouponGridFilter) (int, error)
}

// MaxCouponBatch caps one batch on coupons.
const MaxCouponBatch = 500

// CouponBatchRowError names a coupon a batch refused.
type CouponBatchRowError struct {
	CouponID string
	Message  string
}

// CouponBatchRefusedError is returned when one or more coupons cannot be
// changed. Nothing was written.
type CouponBatchRefusedError struct {
	Rows []CouponBatchRowError
}

func (e *CouponBatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 coupon could not be changed; nothing was changed"
	}
	return fmt.Sprintf("%d coupons could not be changed; nothing was changed", len(e.Rows))
}

// CouponBatchWriter changes many coupons in one transaction, all or
// nothing; unknown coupons are refused with *CouponBatchRefusedError. Both
// return the coupons' codes in the order of ids. SetCouponsActive leaves a
// coupon already in that state as it is; it is not an error.
type CouponBatchWriter interface {
	SetCouponsActive(ctx context.Context, ids []string, active bool) ([]string, error)
	DeleteCoupons(ctx context.Context, ids []string) ([]string, error)
}
