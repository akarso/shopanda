package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeCustomerBatchWriter struct {
	calls   int
	ids     []string
	changes customer.CustomerBatchChanges
	err     error
}

func (f *fakeCustomerBatchWriter) WriteCustomerBatch(_ context.Context, ids []string, changes customer.CustomerBatchChanges) (customer.CustomerBatchResult, error) {
	f.calls++
	f.ids = ids
	f.changes = changes
	return customer.CustomerBatchResult{Changed: ids}, f.err
}

// PR-1997b: the request is checked as a whole before anything is written.
func TestCustomerBatch_Apply(t *testing.T) {
	ctx := context.Background()
	disabled := customer.StatusDisabled
	bogus := customer.Status("gone")
	yes := true
	w := &fakeCustomerBatchWriter{}
	b := admin.NewCustomerBatch(w)

	for _, c := range []struct {
		name    string
		ids     []string
		changes customer.CustomerBatchChanges
		want    string
	}{
		{"no change", []string{pbVariantA}, customer.CustomerBatchChanges{}, "choose at least one change"},
		{"bad status", []string{pbVariantA}, customer.CustomerBatchChanges{Status: &bogus}, "status must be active or disabled"},
		{"empty", nil, customer.CustomerBatchChanges{Status: &disabled}, "select at least one customer"},
		{"too many", make([]string, customer.MaxCustomerBatch+1), customer.CustomerBatchChanges{Status: &disabled}, "change at most 500 customers at once"},
	} {
		_, err := b.Apply(ctx, c.ids, c.changes)
		var appErr *apperror.Error
		if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation || appErr.Message != c.want {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}

	_, err := b.Apply(ctx, []string{pbVariantA, "x", strings.ToUpper(pbVariantA)}, customer.CustomerBatchChanges{EmailVerified: &yes})
	var refused *customer.CustomerBatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (customer.CustomerBatchRowError{CustomerID: "x", Message: "invalid customer id"}) ||
		refused.Rows[1] != (customer.CustomerBatchRowError{CustomerID: pbVariantA, Message: "customer listed twice"}) {
		t.Fatalf("refusal = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("writer called %d times on a refused batch", w.calls)
	}

	res, err := b.Apply(ctx, []string{" " + strings.ToUpper(pbVariantB) + " ", pbVariantA}, customer.CustomerBatchChanges{Status: &disabled})
	if err != nil || w.calls != 1 || len(w.ids) != 2 || w.ids[0] != pbVariantB || w.ids[1] != pbVariantA || w.changes.Status != &disabled {
		t.Fatalf("pass-through: %v %+v %+v", err, w, res)
	}
	w.err = &customer.CustomerBatchRefusedError{Rows: []customer.CustomerBatchRowError{{CustomerID: pbVariantA, Message: "customer not found"}}}
	if _, err := b.Apply(ctx, []string{pbVariantA}, customer.CustomerBatchChanges{Status: &disabled}); !errors.As(err, &refused) {
		t.Fatalf("writer refusal not returned: %v", err)
	}
}
