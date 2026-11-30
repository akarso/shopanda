package admin

import (
	"net/http"
	"strings"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/siteidentity"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// SiteIdentityAdminHandler serves Appearance → Site Identity admin API.
type SiteIdentityAdminHandler struct {
	svc     *siteidentity.Service
	auditor *adminapp.Auditor
}

// NewSiteIdentityAdminHandler creates a SiteIdentityAdminHandler with a default auditor.
func NewSiteIdentityAdminHandler(svc *siteidentity.Service) *SiteIdentityAdminHandler {
	return NewSiteIdentityAdminHandlerWithAuditor(svc, adminapp.NewAuditor(logger.New("info")))
}

// NewSiteIdentityAdminHandlerWithAuditor creates a SiteIdentityAdminHandler with a custom auditor.
func NewSiteIdentityAdminHandlerWithAuditor(svc *siteidentity.Service, auditor *adminapp.Auditor) *SiteIdentityAdminHandler {
	if svc == nil {
		panic("SiteIdentityAdminHandler: nil service")
	}
	if auditor == nil {
		panic("SiteIdentityAdminHandler: nil auditor")
	}
	return &SiteIdentityAdminHandler{svc: svc, auditor: auditor}
}

func (h *SiteIdentityAdminHandler) scopeStoreID(r *http.Request) (string, error) {
	id := strings.TrimSpace(ResolveStoreScopeID(r))
	if id == "" {
		return "", apperror.Validation("store scope required")
	}
	return id, nil
}

func (h *SiteIdentityAdminHandler) audit(r *http.Request, resourceID string, details map[string]interface{}, err error) {
	merged := mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r))
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       adminapp.AuditSettingsChange,
		ResourceType: "site_identity",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

// Get handles GET /api/v1/admin/site-identity.
func (h *SiteIdentityAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storeID, err := h.scopeStoreID(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		view, err := h.svc.Get(r.Context(), storeID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, view)
	}
}

// Put handles PUT /api/v1/admin/site-identity (partial update).
func (h *SiteIdentityAdminHandler) Put() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storeID, err := h.scopeStoreID(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		var patch siteidentity.Patch
		if err := decodeStrict(r, &patch); err != nil {
			h.audit(r, storeID, map[string]interface{}{"store_id": storeID}, err)
			httpshared.JSONError(w, err)
			return
		}
		view, err := h.svc.Apply(r.Context(), storeID, patch)
		h.audit(r, storeID, map[string]interface{}{
			"store_id": storeID,
			"fields":   patch.ChangedFields(),
		}, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, view)
	}
}
