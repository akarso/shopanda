package plugin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type gridHookQueue struct {
	introspectableHookQueue
	typesLimit int
	retried    []string
	err        error
}

func (q *gridHookQueue) ListTypes(_ context.Context, limit int) ([]string, error) {
	q.typesLimit = limit
	return []string{"email.send"}, q.err
}

func (q *gridHookQueue) RetryMany(_ context.Context, ids []string) error {
	q.retried = append(q.retried, ids...)
	return q.err
}

// PR-1918g: the wrap forwards the jobs grid port to the live inner queue.
func TestApp_WrapRequeueNotify_ForwardsGridAdmin(t *testing.T) {
	inner := &gridHookQueue{}
	q := (&plugin.App{}).WrapRequeueNotify(inner)
	g, ok := q.(jobs.GridAdmin)
	if !ok {
		t.Fatalf("%T must implement GridAdmin", q)
	}
	ctx := context.Background()
	if types, err := g.ListTypes(ctx, 7); err != nil || strings.Join(types, ",") != "email.send" || inner.typesLimit != 7 {
		t.Fatalf("ListTypes: %v %v %d", types, err, inner.typesLimit)
	}
	if err := g.RetryMany(ctx, []string{"a", "b"}); err != nil || strings.Join(inner.retried, ",") != "a,b" {
		t.Fatalf("RetryMany: %v %v", err, inner.retried)
	}
	inner.err = errors.New("db down")
	if _, err := g.ListTypes(ctx, 1); err == nil {
		t.Fatal("ListTypes error is passed on")
	}
	if err := g.RetryMany(ctx, []string{"c"}); err == nil {
		t.Fatal("RetryMany error is passed on")
	}
}

func TestApp_WrapRequeueNotify_GridAdminMissing(t *testing.T) {
	q := (&plugin.App{}).WrapRequeueNotify(&introspectableHookQueue{})
	g := q.(jobs.GridAdmin)
	if _, err := g.ListTypes(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "lost jobs.GridAdmin") {
		t.Fatalf("ListTypes: %v", err)
	}
	if err := g.RetryMany(context.Background(), []string{"a"}); err == nil || !strings.Contains(err.Error(), "lost jobs.GridAdmin") {
		t.Fatalf("RetryMany: %v", err)
	}
}
