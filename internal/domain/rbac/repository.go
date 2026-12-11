package rbac

import (
	"context"

	"github.com/akarso/shopanda/internal/domain/identity"
)

// Repository persists editable role permission assignments.
type Repository interface {
	// ListAll returns permissions grouped by admin role.
	ListAll(ctx context.Context) (map[identity.Role][]Permission, error)
	// ReplaceForRole replaces all permissions for a role.
	ReplaceForRole(ctx context.Context, role identity.Role, perms []Permission) error
	// ApplyDefaultsOnce grants each role/permission pair the first time it is
	// applied and records it. A pair applied before is skipped, even when an
	// admin has revoked it since. Existing rows are never removed.
	ApplyDefaultsOnce(ctx context.Context, role identity.Role, perms []Permission) error
}
