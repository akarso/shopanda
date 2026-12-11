package storefront

import (
	"net/http"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/domain/routing"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// RewriteHandler serves catch-all requests that have been resolved by
// ResolverMiddleware. It reads the URLRewrite from the context and
// returns the entity type and ID, allowing upstream consumers (API, frontend)
// to dispatch to the appropriate entity handler.
type RewriteHandler struct {
	storefrontOffHint bool
}

// StorefrontOffMessage is the 404 message for GET / when the built-in
// storefront is disabled (frontend.enabled=false).
const StorefrontOffMessage = "storefront is switched off: set SHOPANDA_FRONTEND_ENABLED=true (frontend.enabled) to serve the shop pages"

// NewRewriteHandler returns a new RewriteHandler.
func NewRewriteHandler() *RewriteHandler {
	return &RewriteHandler{}
}

// WithStorefrontOffHint makes an unresolved GET / say the storefront is off
// and name SHOPANDA_FRONTEND_ENABLED. Other paths keep the plain 404.
func (h *RewriteHandler) WithStorefrontOffHint() *RewriteHandler {
	h.storefrontOffHint = true
	return h
}

// Resolve returns the entity type and ID for a resolved URL rewrite.
func (h *RewriteHandler) Resolve() http.HandlerFunc {
	type resolveResponse struct {
		Type     string `json:"type"`
		EntityID string `json:"entity_id"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		rw := routing.RewriteFrom(r.Context())
		if rw == nil {
			if h.storefrontOffHint && r.URL.Path == "/" {
				httpshared.JSONError(w, apperror.NotFound(StorefrontOffMessage))
				return
			}
			httpshared.JSONError(w, apperror.NotFound("page not found"))
			return
		}
		httpshared.JSON(w, http.StatusOK, resolveResponse{
			Type:     rw.Type(),
			EntityID: rw.EntityID(),
		})
	}
}
