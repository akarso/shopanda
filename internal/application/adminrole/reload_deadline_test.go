package adminrole_test

import (
	"context"
	"sync"
	"testing"
	"time"

	adminroleApp "github.com/akarso/shopanda/internal/application/adminrole"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
)

// hangingRolePermRepo is a hung database connection: ListAll blocks until
// its context is done.
type hangingRolePermRepo struct {
	stubRolePermRepo
	entered   chan struct{}
	enterOnce sync.Once
}

func (h *hangingRolePermRepo) ListAll(ctx context.Context) (map[identity.Role][]rbac.Permission, error) {
	h.enterOnce.Do(func() { close(h.entered) })
	<-ctx.Done()
	return nil, ctx.Err()
}

// PR-1946: a reload read that hangs ends at the deadline (the interval),
// logs adminrole.reload.failed, keeps the current permissions and does not
// block a role write in the meantime.
func TestService_RunReload_HungReadHasDeadline(t *testing.T) {
	t.Cleanup(rbac.ResetEffectivePermissions)

	const interval = 200 * time.Millisecond
	repo := &hangingRolePermRepo{entered: make(chan struct{})}
	svc := adminroleApp.NewService(repo, rbac.NewRegistry())
	rbac.InitEffectivePermissions(map[identity.Role][]rbac.Permission{
		identity.RoleManager: {rbac.ProductsRead, rbac.OrdersRead},
	})

	log := &warnRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunReload(ctx, interval, log)
	}()
	t.Cleanup(func() { cancel(); <-done })

	select {
	case <-repo.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("reload never read the repository")
	}

	// A role write while the read hangs.
	start := time.Now()
	writeDone := make(chan error, 1)
	go func() {
		_, err := svc.UpdateRole(context.Background(), identity.RoleEditor, []string{string(rbac.ProductsRead)})
		writeDone <- err
	}()
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("UpdateRole: %v", err)
		}
		if took := time.Since(start); took > interval {
			t.Fatalf("UpdateRole took %v while a reload hung, want at most the deadline %v", took, interval)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("UpdateRole blocked by a hung reload read for over 2s")
	}

	waitFor(t, "reload.failed warning after the deadline", func() bool {
		return log.count("adminrole.reload.failed") >= 1
	})
	if !rbac.HasPermission(identity.RoleManager, rbac.OrdersRead) {
		t.Fatal("timed-out reload must keep current permissions")
	}
	if !rbac.HasPermission(identity.RoleEditor, rbac.ProductsRead) {
		t.Fatal("role write made during the hung reload was lost")
	}
}

// staleRolePermRepo returns a snapshot taken before release is closed, as a
// slow read that started before a local write would.
type staleRolePermRepo struct {
	stubRolePermRepo
	snapshot  map[identity.Role][]rbac.Permission
	entered   chan struct{}
	enterOnce sync.Once
	release   chan struct{}
}

func (s *staleRolePermRepo) ListAll(ctx context.Context) (map[identity.Role][]rbac.Permission, error) {
	s.enterOnce.Do(func() { close(s.entered) })
	select {
	case <-s.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.snapshot, nil
}

// PR-1946: the reload reads outside the lock; a read that started before a
// local role write must not undo that write when it finishes.
func TestService_RunReload_StaleReadDoesNotUndoLocalWrite(t *testing.T) {
	t.Cleanup(rbac.ResetEffectivePermissions)

	repo := &staleRolePermRepo{
		snapshot: map[identity.Role][]rbac.Permission{
			identity.RoleManager: {rbac.ProductsRead},
		},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	svc := adminroleApp.NewService(repo, rbac.NewRegistry())
	rbac.InitEffectivePermissions(repo.snapshot)

	log := &warnRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunReload(ctx, time.Second, log)
	}()
	t.Cleanup(func() { cancel(); <-done })

	select {
	case <-repo.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reload never read the repository")
	}
	if _, err := svc.UpdateRole(context.Background(), identity.RoleManager, []string{
		string(rbac.ProductsRead), string(rbac.OrdersRead),
	}); err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}
	close(repo.release)
	// Give the reload time to apply (or drop) its stale result.
	time.Sleep(50 * time.Millisecond)

	if !rbac.HasPermission(identity.RoleManager, rbac.OrdersRead) {
		t.Fatal("stale reload undid the local role write")
	}
}
