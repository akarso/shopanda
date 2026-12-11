package checkoutmethod

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

// revisionRaw is a minimal revisioned raw store for conditional write tests.
type revisionRaw struct {
	memoryRawSettings
	next int64
	row  *Settings
}

func (r *revisionRaw) UpsertIfRaw(_ context.Context, s Settings, expected int64) (int64, bool, error) {
	if (expected == 0) != (r.row == nil) || (r.row != nil && r.row.Revision != expected) {
		return 0, false, nil
	}
	r.next++
	s.Revision = r.next
	r.row = &s
	return s.Revision, true, nil
}

func (r *revisionRaw) DeleteIfRaw(_ context.Context, _ Kind, _, _ string, expected int64) (bool, error) {
	if r.row == nil || r.row.Revision != expected {
		return false, nil
	}
	r.row = nil
	return true, nil
}

func TestConditionalRepository(t *testing.T) {
	ctx := context.Background()
	raw := &revisionRaw{}
	repo, err := NewConditionalSchemaRepository(raw, func(Kind, string) Schema { return Schema{} }, nil)
	if err != nil {
		t.Fatal(err)
	}
	on := true
	s := Settings{Kind: KindShipping, Code: "flat_rate", Enabled: &on}
	stale := func(err error) {
		t.Helper()
		if !apperror.Is(err, apperror.CodePreconditionFailed) {
			t.Fatalf("want precondition_failed, got %v", err)
		}
	}

	rev1, err := repo.UpsertIf(ctx, s, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpsertIf(ctx, s, 0) // concurrent create
	stale(err)
	rev2, err := repo.UpsertIf(ctx, s, rev1)
	if err != nil || rev2 == rev1 {
		t.Fatalf("update: rev=%d err=%v", rev2, err)
	}
	_, err = repo.UpsertIf(ctx, s, rev1) // stale update
	stale(err)
	stale(repo.DeleteIf(ctx, KindShipping, "flat_rate", "", rev1))
	if err := repo.DeleteIf(ctx, KindShipping, "flat_rate", "", rev2); err != nil {
		t.Fatal(err)
	}
	rev3, err := repo.UpsertIf(ctx, s, 0) // recreate
	if err != nil {
		t.Fatal(err)
	}
	stale(repo.DeleteIf(ctx, KindShipping, "flat_rate", "", rev2)) // stale after delete and recreate
	_ = rev3
}

func TestConditionalRepository_RejectsStorageWithoutSupport(t *testing.T) {
	if _, err := NewConditionalSchemaRepository(&memoryRawSettings{}, func(Kind, string) Schema { return Schema{} }, nil); err == nil {
		t.Fatal("want error")
	}
}
