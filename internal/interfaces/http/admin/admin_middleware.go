package admin

import (
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
)

const (
	adminStoreIDHeader  = "X-Admin-Store-ID"
	adminLanguageHeader = "X-Admin-Language"
	adminCurrencyHeader = "X-Admin-Currency"
	maxAdminScopeLength = 64
)

// RequireRole rejects requests that do not have the specified role.
// Returns 401 for guests and 403 for authenticated users with wrong role.
func RequireRole(role identity.Role) httpshared.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := auth.IdentityFrom(r.Context())
			if id.IsGuest() {
				httpshared.JSONError(w, apperror.Unauthorized("authentication required"))
				return
			}
			if !id.HasRole(role) {
				httpshared.JSONError(w, apperror.Forbidden("insufficient permissions"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequirePermission rejects requests where the caller's role does not
// grant the specified permission.
// Returns 401 for guests and 403 for authenticated users lacking the permission.
func RequirePermission(perm rbac.Permission) httpshared.Middleware {
	return requirePermission(rbac.HasPermission, perm)
}

func requirePermission(has func(identity.Role, rbac.Permission) bool, perm rbac.Permission) httpshared.Middleware {
	if has == nil {
		has = rbac.HasPermission
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := auth.IdentityFrom(r.Context())
			if id.IsGuest() {
				httpshared.JSONError(w, apperror.Unauthorized("authentication required"))
				return
			}
			if !has(id.Role, perm) {
				httpshared.JSONError(w, apperror.Forbidden("insufficient permissions"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAnyPermission rejects requests where the caller's role grants
// none of the listed permissions. Used when a single route serves
// operations gated by different permissions (PR-1042 cache clear:
// cache.write vs cache.clear_all) and the handler decides which after
// parsing the body.
func RequireAnyPermission(perms ...rbac.Permission) httpshared.Middleware {
	return requireAnyPermission(rbac.HasPermission, perms...)
}

func requireAnyPermission(has func(identity.Role, rbac.Permission) bool, perms ...rbac.Permission) httpshared.Middleware {
	if has == nil {
		has = rbac.HasPermission
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := auth.IdentityFrom(r.Context())
			if id.IsGuest() {
				httpshared.JSONError(w, apperror.Unauthorized("authentication required"))
				return
			}
			for _, perm := range perms {
				if has(id.Role, perm) {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpshared.JSONError(w, apperror.Forbidden("insufficient permissions"))
		})
	}
}

// AdminContextMiddleware injects admin context derived from authenticated
// identity and role permissions. It applies to all authenticated callers
// (admin, manager, editor, support, customer), not just admins. Guest requests
// pass through unchanged. The context contains the caller's ID and resolved
// permissions for that role.
func AdminContextMiddleware() httpshared.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := auth.IdentityFrom(r.Context())
			if id.IsGuest() {
				next.ServeHTTP(w, r)
				return
			}

			perms := rbac.PermissionsForRole(id.Role)
			permStrings := make([]string, 0, len(perms))
			for i := range perms {
				permStrings = append(permStrings, string(perms[i]))
			}

			ctx := (&admin.AdminContext{
				AdminID:     id.UserID,
				Permissions: permStrings,
				StoreID:     sanitizeAdminScopeValue(r.Header.Get(adminStoreIDHeader)),
				Language:    sanitizeAdminScopeValue(r.Header.Get(adminLanguageHeader)),
				Currency:    sanitizeAdminScopeValue(r.Header.Get(adminCurrencyHeader)),
			}).WithContext(r.Context())
			if isAdminAPIPath(r.URL.Path) {
				// Admin REST sees every product regardless of Status (PR-1054)
				// and of four-axis visibility (PR-1056). Storefront paths omit both.
				ctx = catalog.WithOperatorProductReadScope(ctx)
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func sanitizeAdminScopeValue(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if len(value) > maxAdminScopeLength {
		return value[:maxAdminScopeLength]
	}
	return value
}

// isAdminAPIPath matches /api/v1/admin and /api/v1/admin/… only (not
// /api/v1/administrator…).
func isAdminAPIPath(path string) bool {
	return path == "/api/v1/admin" || strings.HasPrefix(path, "/api/v1/admin/")
}

// RequireKindPermission picks the permission by checkout method kind: shippingPerm
// for "shipping", paymentPerm for "payment". Any other kind needs paymentPerm, the
// stricter one, so probing unknown kinds reveals nothing to shipping-only roles.
func RequireKindPermission(kind func(*http.Request) string, shippingPerm, paymentPerm rbac.Permission) httpshared.Middleware {
	return requireKindPermission(rbac.HasPermission, kind, shippingPerm, paymentPerm)
}

func requireKindPermission(has func(identity.Role, rbac.Permission) bool, kind func(*http.Request) string, shippingPerm, paymentPerm rbac.Permission) httpshared.Middleware {
	shipping := requirePermission(has, shippingPerm)
	other := requirePermission(has, paymentPerm)
	return func(next http.Handler) http.Handler {
		onShipping, onOther := shipping(next), other(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if kind(r) == "shipping" {
				onShipping.ServeHTTP(w, r)
				return
			}
			onOther.ServeHTTP(w, r)
		})
	}
}
