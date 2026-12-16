package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeBackInStockUnsubscriber struct {
	calls int
	ids   []string
	at    time.Time
	err   error
}

func (f *fakeBackInStockUnsubscriber) UnsubscribeBackInStockBatch(_ context.Context, ids []string, at time.Time) error {
	f.calls++
	f.ids, f.at = ids, at
	return f.err
}

func isValidation(err error, msg string) bool {
	var appErr *apperror.Error
	return errors.As(err, &appErr) && appErr.Code == apperror.CodeValidation && appErr.Message == msg
}

// PR-1918c2: the selection is checked as a whole before anything is written.
func TestBackInStockUnsubscribe_Apply(t *testing.T) {
	ctx := context.Background()
	w := &fakeBackInStockUnsubscriber{}
	u := admin.NewBackInStockUnsubscribe(w)
	if _, err := u.Apply(ctx, nil); !isValidation(err, "select at least one sign-up") {
		t.Errorf("empty: %v", err)
	}
	if _, err := u.Apply(ctx, make([]string, inventory.MaxBackInStockBatch+1)); !isValidation(err, "select at most 500 sign-ups at once") {
		t.Errorf("too many: %v", err)
	}
	_, err := u.Apply(ctx, []string{pbVariantA, "x", strings.ToUpper(pbVariantA)})
	var refused *inventory.BackInStockRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (inventory.BackInStockRowError{SignupID: "x", Message: "invalid sign-up id"}) ||
		refused.Rows[1] != (inventory.BackInStockRowError{SignupID: pbVariantA, Message: "sign-up listed twice"}) {
		t.Fatalf("refusal = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("writer called %d times before the request was valid", w.calls)
	}
	before := time.Now().UTC()
	ids, err := u.Apply(ctx, []string{" " + strings.ToUpper(pbVariantA) + " "})
	if err != nil || len(ids) != 1 || ids[0] != pbVariantA || w.ids[0] != pbVariantA || w.at.Before(before) || w.at.Location() != time.UTC {
		t.Fatalf("apply: %v %v %+v", ids, err, w)
	}
	w.err = &inventory.BackInStockRefusedError{Rows: []inventory.BackInStockRowError{{SignupID: pbVariantA, Message: "sign-up not found"}}}
	if ids, err := u.Apply(ctx, []string{pbVariantA}); ids != nil || !errors.As(err, &refused) {
		t.Fatalf("writer refusal: %v %v", ids, err)
	}
}

func TestBackInStockSelection(t *testing.T) {
	ids, err := admin.BackInStockSelection([]string{strings.ToUpper(pbVariantA)})
	if err != nil || len(ids) != 1 || ids[0] != pbVariantA {
		t.Fatalf("%v %v", ids, err)
	}
	if _, err := admin.BackInStockSelection([]string{pbVariantA, pbVariantA}); !isValidation(err, pbVariantA+": sign-up listed twice") {
		t.Errorf("twice: %v", err)
	}
	if _, err := admin.BackInStockSelection(nil); !isValidation(err, "select at least one sign-up") {
		t.Errorf("empty: %v", err)
	}
}
