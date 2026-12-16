package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeCouponWriter struct {
	calls   int
	deleted bool
	ids     []string
	active  bool
	codes   []string
	err     error
}

func (f *fakeCouponWriter) SetCouponsActive(_ context.Context, ids []string, active bool) ([]string, error) {
	f.calls++
	f.deleted = false
	f.ids, f.active = ids, active
	return f.codes, f.err
}

func (f *fakeCouponWriter) DeleteCoupons(_ context.Context, ids []string) ([]string, error) {
	f.calls++
	f.deleted = true
	f.ids = ids
	return f.codes, f.err
}

// PR-1918e2: the request is checked as a whole before anything is written.
func TestCouponBatch_Apply(t *testing.T) {
	ctx := context.Background()
	w := &fakeCouponWriter{codes: []string{"SAVE10", "SAVE20"}}
	b := admin.NewCouponBatch(w)
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"

	ids, codes, err := b.Apply(ctx, []string{" " + strings.ToUpper(id1) + " ", id2}, admin.CouponDeactivate)
	if err != nil || strings.Join(ids, ",") != id1+","+id2 || strings.Join(codes, ",") != "SAVE10,SAVE20" ||
		w.calls != 1 || w.deleted || w.active || strings.Join(w.ids, ",") != id1+","+id2 {
		t.Fatalf("deactivate: %v %v %v %+v", ids, codes, err, w)
	}
	if _, _, err := b.Apply(ctx, []string{id1}, admin.CouponActivate); err != nil || w.deleted || !w.active {
		t.Fatalf("activate: %v %+v", err, w)
	}
	if _, codes, err := b.Apply(ctx, []string{id2}, admin.CouponDelete); err != nil || !w.deleted || strings.Join(w.ids, ",") != id2 || len(codes) != 2 {
		t.Fatalf("delete: %v %+v", err, w)
	}

	w.calls = 0
	tooMany := make([]string, promotion.MaxCouponBatch+1)
	for i := range tooMany {
		tooMany[i] = id1
	}
	for name, tc := range map[string]struct {
		ids    []string
		action admin.CouponBatchAction
	}{
		"bad action": {[]string{id1}, "archive"},
		"empty":      {nil, admin.CouponActivate},
		"too many":   {tooMany, admin.CouponDelete},
	} {
		_, _, err := b.Apply(ctx, tc.ids, tc.action)
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != apperror.CodeValidation {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
	}
	full := make([]string, promotion.MaxCouponBatch)
	for i := range full {
		full[i] = "x"
	}
	_, _, err = b.Apply(ctx, full, admin.CouponActivate)
	var refused *promotion.CouponBatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != promotion.MaxCouponBatch {
		t.Fatalf("500 bad ids are checked, not capped: %v", err)
	}

	_, _, err = b.Apply(ctx, []string{"nope", id1, id1}, admin.CouponDelete)
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (promotion.CouponBatchRowError{CouponID: "nope", Message: "invalid coupon id"}) ||
		refused.Rows[1] != (promotion.CouponBatchRowError{CouponID: id1, Message: "coupon listed twice"}) {
		t.Fatalf("refused = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("nothing is written when the request is refused: %d calls", w.calls)
	}

	w.err = &promotion.CouponBatchRefusedError{Rows: []promotion.CouponBatchRowError{{CouponID: id1, Message: "coupon not found"}}}
	for _, action := range []admin.CouponBatchAction{admin.CouponActivate, admin.CouponDelete} {
		if ids, codes, err := b.Apply(ctx, []string{id1}, action); !errors.As(err, &refused) || ids != nil || codes != nil {
			t.Fatalf("%s: writer refusal passes through: %v %v %v", action, ids, codes, err)
		}
	}
}
