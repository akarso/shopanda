package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakePageWriter struct {
	calls   int
	ids     []string
	active  bool
	changed []*cms.Page
	err     error
}

func (f *fakePageWriter) SetPagesActive(_ context.Context, ids []string, active bool) ([]*cms.Page, error) {
	f.calls++
	f.ids, f.active = ids, active
	return f.changed, f.err
}

// PR-1918f: the request is checked as a whole before anything is written.
func TestPageBatch_Apply(t *testing.T) {
	ctx := context.Background()
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"
	page := cms.NewPageFromDB(id1, "about", "About", "", "", false, time.Now(), time.Now())
	w := &fakePageWriter{changed: []*cms.Page{page}}
	b := admin.NewPageBatch(w)

	ids, changed, err := b.Apply(ctx, []string{" " + strings.ToUpper(id1) + " ", id2}, admin.PageUnpublish)
	if err != nil || strings.Join(ids, ",") != id1+","+id2 || len(changed) != 1 || changed[0] != page ||
		w.calls != 1 || w.active || strings.Join(w.ids, ",") != id1+","+id2 {
		t.Fatalf("unpublish: %v %v %v %+v", ids, changed, err, w)
	}
	if _, _, err := b.Apply(ctx, []string{id1}, admin.PagePublish); err != nil || !w.active {
		t.Fatalf("publish: %v %+v", err, w)
	}

	w.calls = 0
	tooMany := make([]string, cms.MaxActiveBatch+1)
	for i := range tooMany {
		tooMany[i] = id1
	}
	for name, tc := range map[string]struct {
		ids    []string
		action admin.PageBatchAction
	}{
		"bad action": {[]string{id1}, "delete"},
		"empty":      {nil, admin.PagePublish},
		"too many":   {tooMany, admin.PagePublish},
	} {
		_, _, err := b.Apply(ctx, tc.ids, tc.action)
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != apperror.CodeValidation {
			t.Errorf("%s: err = %v, want validation", name, err)
		}
	}
	full := make([]string, cms.MaxActiveBatch)
	for i := range full {
		full[i] = "x"
	}
	_, _, err = b.Apply(ctx, full, admin.PagePublish)
	var refused *cms.BatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != cms.MaxActiveBatch {
		t.Fatalf("500 bad ids are checked, not capped: %v", err)
	}

	_, _, err = b.Apply(ctx, []string{"nope", id1, id1}, admin.PagePublish)
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (cms.BatchRowError{PageID: "nope", Message: "invalid page id"}) ||
		refused.Rows[1] != (cms.BatchRowError{PageID: id1, Message: "page listed twice"}) {
		t.Fatalf("refused = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("nothing is written when the request is refused: %d calls", w.calls)
	}

	w.err = &cms.BatchRefusedError{Rows: []cms.BatchRowError{{PageID: id1, Message: "page not found"}}}
	if ids, changed, err := b.Apply(ctx, []string{id1}, admin.PagePublish); !errors.As(err, &refused) || ids != nil || changed != nil {
		t.Fatalf("writer refusal passes through: %v %v %v", ids, changed, err)
	}
}

func TestNewPageBatch_NilWriter(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("nil writer: want panic")
		}
	}()
	admin.NewPageBatch(nil)
}
