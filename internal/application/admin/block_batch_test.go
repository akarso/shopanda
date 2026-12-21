package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeBlockWriter struct {
	calls   int
	ids     []string
	active  bool
	changed []string
	err     error
}

func (f *fakeBlockWriter) SetBlocksActive(_ context.Context, ids []string, active bool) ([]string, error) {
	f.calls++
	f.ids, f.active = ids, active
	return f.changed, f.err
}

// PR-1918f2: the request is checked as a whole before anything is written.
func TestBlockBatch_Apply(t *testing.T) {
	ctx := context.Background()
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"
	w := &fakeBlockWriter{changed: []string{id1}}
	b := admin.NewBlockBatch(w)

	ids, changed, err := b.Apply(ctx, []string{" " + strings.ToUpper(id1) + " ", id2}, admin.BlockDeactivate)
	if err != nil || strings.Join(ids, ",") != id1+","+id2 || len(changed) != 1 || changed[0] != id1 ||
		w.calls != 1 || w.active || strings.Join(w.ids, ",") != id1+","+id2 {
		t.Fatalf("unpublish: %v %v %v %+v", ids, changed, err, w)
	}
	if _, _, err := b.Apply(ctx, []string{id1}, admin.BlockActivate); err != nil || !w.active {
		t.Fatalf("publish: %v %+v", err, w)
	}

	w.calls = 0
	tooMany := make([]string, cms.MaxBlockBatch+1)
	for i := range tooMany {
		tooMany[i] = id1
	}
	for name, tc := range map[string]struct {
		ids    []string
		action admin.BlockBatchAction
	}{
		"bad action": {[]string{id1}, "publish"},
		"empty":      {nil, admin.BlockActivate},
		"too many":   {tooMany, admin.BlockActivate},
	} {
		_, _, err := b.Apply(ctx, tc.ids, tc.action)
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != apperror.CodeValidation {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
	}
	full := make([]string, cms.MaxBlockBatch)
	for i := range full {
		full[i] = "x"
	}
	_, _, err = b.Apply(ctx, full, admin.BlockActivate)
	var refused *cms.BlockBatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != cms.MaxBlockBatch {
		t.Fatalf("500 bad ids are checked, not capped: %v", err)
	}

	_, _, err = b.Apply(ctx, []string{"nope", id1, id1}, admin.BlockActivate)
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (cms.BlockBatchRowError{BlockID: "nope", Message: "invalid block id"}) ||
		refused.Rows[1] != (cms.BlockBatchRowError{BlockID: id1, Message: "block listed twice"}) {
		t.Fatalf("refused = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("nothing is written when the request is refused: %d calls", w.calls)
	}

	w.err = &cms.BlockBatchRefusedError{Rows: []cms.BlockBatchRowError{{BlockID: id1, Message: "block not found"}}}
	if ids, changed, err := b.Apply(ctx, []string{id1}, admin.BlockActivate); !errors.As(err, &refused) || ids != nil || changed != nil {
		t.Fatalf("writer refusal passes through: %v %v %v", ids, changed, err)
	}
}

func TestNewBlockBatch_NilWriter(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("nil writer: want panic")
		}
	}()
	admin.NewBlockBatch(nil)
}
