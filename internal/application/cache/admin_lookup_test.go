package cache_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// lookupCache adds the optional admin ports to the fake.
type lookupCache struct {
	*fakeAdminCache
	asked     []string
	limits    []int
	more      bool
	listErr   error
	tagN      int64
	approx    bool
	prefixN   int64
	countErr  error
	waitOnCtx bool
	gotLimit  int64
}

func (c *lookupCache) ListKeys(_ context.Context, prefix string, limit int) ([]string, bool, error) {
	c.asked = append(c.asked, prefix)
	c.limits = append(c.limits, limit)
	if c.listErr != nil {
		return nil, false, c.listErr
	}
	return []string{prefix + "a", prefix + "b"}, c.more, nil
}

func (c *lookupCache) CountTag(ctx context.Context, tag string) (int64, bool, error) {
	c.asked = append(c.asked, "tag:"+tag)
	if c.waitOnCtx {
		<-ctx.Done()
		return 0, false, ctx.Err()
	}
	return c.tagN, c.approx, c.countErr
}

func (c *lookupCache) CountPrefix(ctx context.Context, prefix string, limit int64) (int64, error) {
	c.asked = append(c.asked, "prefix:"+prefix)
	c.gotLimit = limit
	if c.waitOnCtx {
		<-ctx.Done()
		return 0, errors.New("wrapped: " + ctx.Err().Error())
	}
	return c.prefixN, c.countErr
}

// PR-1906c2
func TestAdminService_ListKeys(t *testing.T) {
	ctx := context.Background()
	backend := &lookupCache{fakeAdminCache: newFakeAdminCache(), more: true}
	svc := cacheapp.NewAdminService(backend, nil)
	got, err := svc.ListKeys(ctx, " fp")
	if err != nil || !got.Supported || !got.More || strings.Join(got.Keys, ",") != " fpa, fpb" {
		t.Fatalf("ListKeys = %+v %v", got, err)
	}
	if backend.asked[0] != " fp" || backend.limits[0] != 50 {
		t.Fatalf("the prefix is passed as typed, with the limit: %q %v", backend.asked, backend.limits)
	}
	for _, p := range []string{"fp", "éé", strings.Repeat("é", 513)} {
		if _, err := svc.ListKeys(ctx, p); !apperror.Is(err, apperror.CodeValidation) {
			t.Fatalf("ListKeys(%d runes) = %v", len([]rune(p)), err)
		}
	}
	if got, err := svc.ListKeys(ctx, strings.Repeat("é", 512)); err != nil || !got.Supported {
		t.Fatalf("512 characters are allowed: %v", err)
	}
	if got, err := svc.ListKeys(ctx, "ééé"); err != nil || !got.Supported {
		t.Fatalf("3 characters are allowed: %v", err)
	}
	backend.listErr = errors.New("boom")
	if _, err := svc.ListKeys(ctx, "fpc"); err == nil || err.Error() != "boom" {
		t.Fatalf("error = %v", err)
	}

	plain := cacheapp.NewAdminService(newFakeAdminCache(), nil)
	got, err = plain.ListKeys(ctx, "fpc")
	if err != nil || got.Supported || got.Keys == nil || len(got.Keys) != 0 || got.More {
		t.Fatalf("no lister: %+v %v", got, err)
	}
	if _, err := plain.ListKeys(ctx, "f"); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("the prefix is checked first: %v", err)
	}
}

func TestAdminService_Count(t *testing.T) {
	ctx := context.Background()
	backend := &lookupCache{fakeAdminCache: newFakeAdminCache(), tagN: 7, approx: true, prefixN: 12}
	svc := cacheapp.NewAdminService(backend, nil)
	if got, err := svc.Count(ctx, cacheapp.ClearRequest{Tag: " product:1 "}); err != nil || got != (cacheapp.CountResult{Known: true, Count: 7, Approximate: true}) {
		t.Fatalf("tag count = %+v %v", got, err)
	}
	if got, err := svc.Count(ctx, cacheapp.ClearRequest{Prefix: " fpc:"}); err != nil || got != (cacheapp.CountResult{Known: true, Count: 12}) {
		t.Fatalf("prefix count = %+v %v", got, err)
	}
	if strings.Join(backend.asked, ",") != "tag:product:1,prefix: fpc:" || backend.gotLimit != 10000 {
		t.Fatalf("asked %q, limit %d", backend.asked, backend.gotLimit)
	}
	backend.prefixN = 10000
	if got, _ := svc.Count(ctx, cacheapp.ClearRequest{Prefix: "fpc:"}); !got.AtLeast || got.Count != 10000 || !got.Known {
		t.Fatalf("capped = %+v", got)
	}
	backend.prefixN = 9999
	if got, _ := svc.Count(ctx, cacheapp.ClearRequest{Prefix: "fpc:"}); got.AtLeast {
		t.Fatalf("under the cap = %+v", got)
	}
	for _, req := range []cacheapp.ClearRequest{{Key: "k"}, {All: true}} {
		if got, err := svc.Count(ctx, req); err != nil || got != (cacheapp.CountResult{}) {
			t.Fatalf("%+v is not counted: %+v %v", req, got, err)
		}
	}
	for _, req := range []cacheapp.ClearRequest{{}, {Tag: "a", Prefix: "b"}, {Tag: " "}} {
		if _, err := svc.Count(ctx, req); !apperror.Is(err, apperror.CodeValidation) {
			t.Fatalf("%+v: %v", req, err)
		}
	}
	backend.countErr = errors.New("boom")
	if _, err := svc.Count(ctx, cacheapp.ClearRequest{Tag: "t"}); err == nil {
		t.Fatal("a tag count error is returned")
	}
	if _, err := svc.Count(ctx, cacheapp.ClearRequest{Prefix: "p"}); err == nil {
		t.Fatal("a prefix count error is returned")
	}
	backend.countErr = fmt.Errorf("pg: %w", context.DeadlineExceeded)
	if got, err := svc.Count(ctx, cacheapp.ClearRequest{Tag: "t"}); err != nil || got.Known {
		t.Fatalf("the backend's own timeout is unknown too: %+v %v", got, err)
	}
	backend.countErr = nil
	backend.waitOnCtx = true
	t.Cleanup(cacheapp.SetCountTimeout(20 * time.Millisecond))
	if got, err := svc.Count(ctx, cacheapp.ClearRequest{Tag: "t"}); err != nil || got.Known {
		t.Fatalf("a slow tag count is unknown: %+v %v", got, err)
	}
	if got, err := svc.Count(ctx, cacheapp.ClearRequest{Prefix: "p"}); err != nil || got.Known {
		t.Fatalf("a slow prefix count with a wrapped error is unknown: %+v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.Count(cancelled, cacheapp.ClearRequest{Tag: "t"}); err == nil {
		t.Fatal("a cancelled request is an error, not unknown")
	}

	plain := cacheapp.NewAdminService(newFakeAdminCache(), nil)
	for _, req := range []cacheapp.ClearRequest{{Tag: "t"}, {Prefix: "p"}} {
		if got, err := plain.Count(ctx, req); err != nil || got.Known {
			t.Fatalf("no counter: %+v %v", got, err)
		}
	}
}
