package postgres_test

import (
	"context"
	"testing"

	adminroleApp "github.com/akarso/shopanda/internal/application/adminrole"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// PR-1938: a plugin default permission is granted once. After an admin
// revokes it, the next serve start (SyncPluginDefaults) must not grant it
// again.
func TestSyncPluginDefaults_RevokedDefaultStaysRevoked(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	t.Cleanup(rbac.ResetEffectivePermissions)

	const perm = rbac.Permission("test1938.reports.read")
	role := identity.RoleManager
	ctx := context.Background()

	cleanup := func() {
		db.Exec(`DELETE FROM role_permissions WHERE permission = $1`, string(perm))                 //nolint:errcheck
		db.Exec(`DELETE FROM role_permission_defaults_applied WHERE permission = $1`, string(perm)) //nolint:errcheck
	}
	cleanup()
	t.Cleanup(cleanup)

	repo, err := postgres.NewRolePermissionRepo(db)
	if err != nil {
		t.Fatalf("NewRolePermissionRepo: %v", err)
	}
	reg := rbac.NewRegistry()
	if err := reg.Register(perm, role); err != nil {
		t.Fatalf("Register: %v", err)
	}
	reg.Freeze()
	svc := adminroleApp.NewService(repo, reg)

	// First start: default granted.
	if err := svc.SyncPluginDefaults(ctx); err != nil {
		t.Fatalf("SyncPluginDefaults (first): %v", err)
	}
	if !rolePermissionsContain(t, repo, role, perm) {
		t.Fatalf("after first sync: %s missing %q, want granted", role, perm)
	}

	// Admin revokes it.
	before, err := repo.ListAll(ctx)
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	var kept []string
	for _, p := range before[role] {
		if p != perm {
			kept = append(kept, string(p))
		}
	}
	if _, err := svc.UpdateRole(ctx, role, kept); err != nil {
		t.Fatalf("UpdateRole (revoke): %v", err)
	}

	// Next start: must stay revoked.
	if err := svc.SyncPluginDefaults(ctx); err != nil {
		t.Fatalf("SyncPluginDefaults (second): %v", err)
	}
	if rolePermissionsContain(t, repo, role, perm) {
		t.Fatalf("after restart: %s has %q again, want it to stay revoked", role, perm)
	}
	if rbac.HasPermission(role, perm) {
		t.Fatalf("after restart: effective permissions grant %q to %s, want revoked", perm, role)
	}
}

func rolePermissionsContain(t *testing.T, repo *postgres.RolePermissionRepo, role identity.Role, perm rbac.Permission) bool {
	t.Helper()
	all, err := repo.ListAll(context.Background())
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	for _, p := range all[role] {
		if p == perm {
			return true
		}
	}
	return false
}
