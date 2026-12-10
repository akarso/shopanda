package adminrole_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	adminroleApp "github.com/akarso/shopanda/internal/application/adminrole"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
)

// warnRecorder captures Warn events; RunReload logs from its own goroutine.
type warnRecorder struct {
	mu    sync.Mutex
	warns []string
}

func (r *warnRecorder) Info(string, map[string]interface{})         {}
func (r *warnRecorder) Error(string, error, map[string]interface{}) {}
func (r *warnRecorder) Warn(event string, _ map[string]interface{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warns = append(r.warns, event)
}

func (r *warnRecorder) count(event string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, w := range r.warns {
		if w == event {
			n++
		}
	}
	return n
}

// failingRolePermRepo returns an error from ListAll once fail is set.
type failingRolePermRepo struct {
	stubRolePermRepo
	fail  atomic.Bool
	calls atomic.Int32
}

func (f *failingRolePermRepo) ListAll(ctx context.Context) (map[identity.Role][]rbac.Permission, error) {
	f.calls.Add(1)
	if f.fail.Load() {
		return nil, errors.New("db down")
	}
	return f.stubRolePermRepo.ListAll(ctx)
}

func runReloadInBackground(ctx context.Context, svc *adminroleApp.Service, log *warnRecorder) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunReload(ctx, 5*time.Millisecond, log)
	}()
	return done
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestService_RunReload_PicksUpRoleChangeFromOtherProcess(t *testing.T) {
	t.Cleanup(rbac.ResetEffectivePermissions)

	boot := map[identity.Role][]rbac.Permission{
		identity.RoleManager: {rbac.ProductsRead, rbac.OrdersRead},
	}
	repo := &stubRolePermRepo{assignments: boot}
	svcA := adminroleApp.NewService(repo, rbac.NewRegistry())
	svcB := adminroleApp.NewService(repo, rbac.NewRegistry())

	// Process A revokes orders.read.
	if _, err := svcA.UpdateRole(context.Background(), identity.RoleManager, []string{string(rbac.ProductsRead)}); err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}
	// The effective store is process-global; put B's copy back to what B
	// loaded at boot, as a separate replica would still hold it.
	rbac.InitEffectivePermissions(map[identity.Role][]rbac.Permission{
		identity.RoleManager: {rbac.ProductsRead, rbac.OrdersRead},
	})
	if !rbac.HasPermission(identity.RoleManager, rbac.OrdersRead) {
		t.Fatal("precondition: B still grants orders.read")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := runReloadInBackground(ctx, svcB, &warnRecorder{})
	t.Cleanup(func() { cancel(); <-done })

	waitFor(t, "B to drop orders.read", func() bool {
		return !rbac.HasPermission(identity.RoleManager, rbac.OrdersRead)
	})
	if !rbac.HasPermission(identity.RoleManager, rbac.ProductsRead) {
		t.Fatal("products.read must stay granted")
	}
}

func TestService_RunReload_RepoErrorKeepsPermissions(t *testing.T) {
	t.Cleanup(rbac.ResetEffectivePermissions)

	repo := &failingRolePermRepo{stubRolePermRepo: stubRolePermRepo{
		assignments: map[identity.Role][]rbac.Permission{
			identity.RoleManager: {rbac.OrdersRead},
		},
	}}
	svc := adminroleApp.NewService(repo, rbac.NewRegistry())
	if err := svc.LoadEffective(context.Background()); err != nil {
		t.Fatalf("LoadEffective: %v", err)
	}
	repo.fail.Store(true)
	before := repo.calls.Load()

	log := &warnRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := runReloadInBackground(ctx, svc, log)
	t.Cleanup(func() { cancel(); <-done })

	waitFor(t, "two failed reloads", func() bool {
		return repo.calls.Load()-before >= 2 && log.count("adminrole.reload.failed") >= 2
	})
	if !rbac.HasPermission(identity.RoleManager, rbac.OrdersRead) {
		t.Fatal("failed reload must keep current permissions")
	}
}

func TestService_RunReload_StopsOnCancel(t *testing.T) {
	t.Cleanup(rbac.ResetEffectivePermissions)

	svc := adminroleApp.NewService(&stubRolePermRepo{}, rbac.NewRegistry())
	ctx, cancel := context.WithCancel(context.Background())
	done := runReloadInBackground(ctx, svc, &warnRecorder{})
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunReload did not return after cancel")
	}
}
