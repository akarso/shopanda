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

type fakeActiveWriter struct {
	calls  int
	ids    []string
	active bool
	err    error
}

func (f *fakeActiveWriter) SetPromotionsActive(_ context.Context, ids []string, active bool) error {
	f.calls++
	f.ids, f.active = ids, active
	return f.err
}

// PR-1918e: the request is checked as a whole before anything is written.
func TestPromotionBatch_Apply(t *testing.T) {
	ctx := context.Background()
	w := &fakeActiveWriter{}
	b := admin.NewPromotionBatch(w)
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"

	ids, err := b.Apply(ctx, []string{" " + strings.ToUpper(id1) + " ", id2}, admin.PromotionDeactivate)
	if err != nil || strings.Join(ids, ",") != id1+","+id2 || w.calls != 1 || w.active || strings.Join(w.ids, ",") != id1+","+id2 {
		t.Fatalf("deactivate: %v %v %+v", ids, err, w)
	}
	if _, err := b.Apply(ctx, []string{id1}, admin.PromotionActivate); err != nil || !w.active {
		t.Fatalf("activate: %v %+v", err, w)
	}

	w.calls = 0
	tooMany := make([]string, promotion.MaxActiveBatch+1)
	for i := range tooMany {
		tooMany[i] = id1
	}
	for name, tc := range map[string]struct {
		ids    []string
		action admin.PromotionBatchAction
	}{
		"bad action": {[]string{id1}, "delete"},
		"empty":      {nil, admin.PromotionActivate},
		"too many":   {tooMany, admin.PromotionActivate},
	} {
		_, err := b.Apply(ctx, tc.ids, tc.action)
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != apperror.CodeValidation {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
	}
	full := make([]string, promotion.MaxActiveBatch)
	for i := range full {
		full[i] = "x"
	}
	_, err = b.Apply(ctx, full, admin.PromotionActivate)
	var refused *promotion.BatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != promotion.MaxActiveBatch {
		t.Fatalf("500 bad ids are checked, not capped: %v", err)
	}

	_, err = b.Apply(ctx, []string{"nope", id1, id1}, admin.PromotionActivate)
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (promotion.BatchRowError{PromotionID: "nope", Message: "invalid promotion id"}) ||
		refused.Rows[1] != (promotion.BatchRowError{PromotionID: id1, Message: "promotion listed twice"}) {
		t.Fatalf("refused = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("nothing is written when the request is refused: %d calls", w.calls)
	}

	w.err = &promotion.BatchRefusedError{Rows: []promotion.BatchRowError{{PromotionID: id1, Message: "promotion not found"}}}
	if _, err := b.Apply(ctx, []string{id1}, admin.PromotionActivate); !errors.As(err, &refused) {
		t.Fatalf("writer refusal passes through: %v", err)
	}
	if got := (&promotion.BatchRefusedError{Rows: []promotion.BatchRowError{{}, {}}}).Error(); got != "2 promotions could not be changed; nothing was changed" {
		t.Fatalf("Error() = %q", got)
	}
	if got := w.err.Error(); got != "1 promotion could not be changed; nothing was changed" {
		t.Fatalf("Error() = %q", got)
	}
}
