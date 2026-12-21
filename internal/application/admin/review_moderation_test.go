package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/review"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeModerationWriter struct {
	calls  int
	ids    []string
	action review.Moderation
	err    error
}

func (f *fakeModerationWriter) ModerateReviews(_ context.Context, ids []string, action review.Moderation) error {
	f.calls++
	f.ids, f.action = ids, action
	return f.err
}

// PR-1918c: the request is checked as a whole before anything is written.
func TestReviewModeration_Apply(t *testing.T) {
	ctx := context.Background()
	w := &fakeModerationWriter{}
	m := admin.NewReviewModeration(w)

	for _, c := range []struct {
		name   string
		ids    []string
		action review.Moderation
		want   string
	}{
		{"bad action", []string{pbVariantA}, "delete", "action must be approve or reject"},
		{"empty", nil, review.ModerationApprove, "select at least one review"},
		{"too many", make([]string, review.MaxModerationBatch+1), review.ModerationReject, "moderate at most 500 reviews at once"},
	} {
		_, err := m.Apply(ctx, c.ids, c.action)
		var appErr *apperror.Error
		if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation || appErr.Message != c.want {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}

	_, err := m.Apply(ctx, []string{pbVariantA, "x", strings.ToUpper(pbVariantA)}, review.ModerationApprove)
	var refused *review.ModerationRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (review.ModerationRowError{ReviewID: "x", Message: "invalid review id"}) ||
		refused.Rows[1] != (review.ModerationRowError{ReviewID: pbVariantA, Message: "review listed twice"}) {
		t.Fatalf("refusal = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("writer called %d times before the request was valid", w.calls)
	}

	ids, err := m.Apply(ctx, []string{" " + strings.ToUpper(pbVariantA) + " "}, review.ModerationReject)
	if err != nil || len(ids) != 1 || ids[0] != pbVariantA || w.calls != 1 || w.ids[0] != pbVariantA || w.action != review.ModerationReject {
		t.Fatalf("apply: %v %v %+v", ids, err, w)
	}
	w.err = &review.ModerationRefusedError{Rows: []review.ModerationRowError{{ReviewID: pbVariantA, Message: "review not found"}}}
	if ids, err := m.Apply(ctx, []string{pbVariantA}, review.ModerationApprove); ids != nil || !errors.As(err, &refused) {
		t.Fatalf("writer refusal: %v %v", ids, err)
	}
}
