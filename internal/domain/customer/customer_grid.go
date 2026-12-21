package customer

import (
	"context"
	"fmt"
)

// MaxCustomerBatch is the most customers one batch change may name
// (PR-1997b).
const MaxCustomerBatch = 500

// CustomerSort is a sortable column of the admin customer grid.
type CustomerSort string

const (
	SortCreatedAt       CustomerSort = "created_at"
	SortStatus          CustomerSort = "status"
	SortEmailVerifiedAt CustomerSort = "email_verified_at"
)

// ParseCustomerSort reads "column" or "-column" (descending); "" is newest
// first.
func ParseCustomerSort(s string) (CustomerSort, bool, error) {
	if s == "" {
		return SortCreatedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch CustomerSort(s) {
	case SortCreatedAt, SortStatus, SortEmailVerifiedAt:
		return CustomerSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be one of created_at, status, email_verified_at (prefix - for descending)")
}

// CustomerGridFilter selects one page of the admin customer grid. Name
// matches the full name, Email the email (case-insensitive substrings,
// empty = no filter). Rows are ordered by Sort (Desc reverses it), then by
// id in the same direction. Sorting by email_verified_at puts unverified
// customers first when ascending and last when descending.
type CustomerGridFilter struct {
	Name   string
	Email  string
	Sort   CustomerSort
	Desc   bool
	Offset int
	Limit  int
}

// CustomerGridReader lists the admin customer grid and counts the rows the
// same filter matches.
type CustomerGridReader interface {
	ListCustomerGrid(ctx context.Context, filter CustomerGridFilter) ([]Customer, error)
	CountCustomerGrid(ctx context.Context, filter CustomerGridFilter) (int, error)
}

// CustomerBatchChanges is what a batch change sets; nil fields stay as they
// are. Status disabled also ends the customer's sessions. EmailVerified true
// sets the verification date where it is empty (an existing date is kept);
// false clears it.
type CustomerBatchChanges struct {
	Status        *Status
	EmailVerified *bool
}

// CustomerBatchResult lists, in request order, the customers a batch
// changed and the ones that were already in the target state.
type CustomerBatchResult struct {
	Changed   []string
	Unchanged []string
}

// CustomerBatchRowError names a customer a batch refused.
type CustomerBatchRowError struct {
	CustomerID string
	Message    string
}

// CustomerBatchRefusedError is returned when one or more customers cannot be
// changed. Nothing was written.
type CustomerBatchRefusedError struct {
	Rows []CustomerBatchRowError
}

func (e *CustomerBatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 customer could not be changed; nothing was changed"
	}
	return fmt.Sprintf("%d customers could not be changed; nothing was changed", len(e.Rows))
}

// CustomerBatchWriter applies one batch change in one transaction, all or
// nothing. It refuses unknown customers and admin-role accounts with
// *CustomerBatchRefusedError.
type CustomerBatchWriter interface {
	WriteCustomerBatch(ctx context.Context, ids []string, changes CustomerBatchChanges) (CustomerBatchResult, error)
}
