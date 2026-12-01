package admin

import (
	"net/http"
	"strings"
	"sync"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ThemesAdminHandler serves admin theme catalog and activation endpoints.
type ThemesAdminHandler struct {
	catalog *themeapp.Catalog
	auditor *adminapp.Auditor
	mu      sync.Mutex
	// OnActivated is optional; called after a successful activate with store id,
	// load path, and theme code. Wire swaps the storefront engine only when
	// storeID is the process default store (or when no default store exists).
	OnActivated func(storeID, path, code string) error
}

// NewThemesAdminHandler creates a ThemesAdminHandler with a default auditor.
func NewThemesAdminHandler(catalog *themeapp.Catalog) *ThemesAdminHandler {
	return NewThemesAdminHandlerWithAuditor(catalog, adminapp.NewAuditor(logger.New("info")))
}

// NewThemesAdminHandlerWithAuditor creates a ThemesAdminHandler with a custom auditor.
func NewThemesAdminHandlerWithAuditor(catalog *themeapp.Catalog, auditor *adminapp.Auditor) *ThemesAdminHandler {
	if catalog == nil {
		panic("ThemesAdminHandler: nil catalog")
	}
	if auditor == nil {
		panic("ThemesAdminHandler: nil auditor")
	}
	return &ThemesAdminHandler{catalog: catalog, auditor: auditor}
}

type themeCatalogJSON struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Parent        string `json:"parent,omitempty"`
	HasScreenshot bool   `json:"has_screenshot"`
}

type themesListResponse struct {
	Themes []themeCatalogJSON `json:"themes"`
	Active themeapp.Active    `json:"active"`
}

type activateThemeRequest struct {
	Code string `json:"code"`
}

func (h *ThemesAdminHandler) scopeStoreID(r *http.Request) (string, error) {
	id := strings.TrimSpace(ResolveStoreScopeID(r))
	if id == "" {
		return "", apperror.Validation("store scope required")
	}
	return id, nil
}

func (h *ThemesAdminHandler) audit(r *http.Request, resourceID string, details map[string]interface{}, err error) {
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
		ResourceType: "theme",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

// List handles GET /api/v1/admin/themes.
func (h *ThemesAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storeID, err := h.scopeStoreID(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		entries, err := h.catalog.List(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		active, err := h.catalog.Resolve(r.Context(), storeID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		themes := make([]themeCatalogJSON, 0, len(entries))
		for _, e := range entries {
			themes = append(themes, themeEntryJSON(e))
		}
		httpshared.JSON(w, http.StatusOK, themesListResponse{
			Themes: themes,
			Active: active,
		})
	}
}

// Activate handles PUT /api/v1/admin/themes/active.
func (h *ThemesAdminHandler) Activate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storeID, err := h.scopeStoreID(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		var body activateThemeRequest
		if err := decodeStrict(r, &body); err != nil {
			h.audit(r, storeID, map[string]interface{}{
				"store_id": storeID,
				"fields":   []string{"appearance.active_theme"},
			}, err)
			httpshared.JSONError(w, err)
			return
		}

		h.mu.Lock()
		defer h.mu.Unlock()

		prev, prevErr := h.catalog.ActiveCode(r.Context(), storeID)
		if prevErr != nil {
			h.audit(r, storeID, map[string]interface{}{
				"store_id": storeID,
				"fields":   []string{"appearance.active_theme"},
			}, prevErr)
			httpshared.JSONError(w, prevErr)
			return
		}

		active, err := h.catalog.Activate(r.Context(), storeID, body.Code)
		details := map[string]interface{}{
			"store_id": storeID,
			"code":     strings.TrimSpace(body.Code),
			"fields":   []string{"appearance.active_theme"},
		}
		if err != nil {
			h.audit(r, storeID, details, err)
			httpshared.JSONError(w, err)
			return
		}
		if h.OnActivated != nil && active.Warning == "" {
			if reloadErr := h.OnActivated(storeID, active.Path, active.Code); reloadErr != nil {
				if restoreErr := h.catalog.RestoreActive(r.Context(), storeID, prev); restoreErr != nil {
					details["restore_error"] = restoreErr.Error()
				}
				h.audit(r, storeID, details, reloadErr)
				httpshared.JSONError(w, reloadErr)
				return
			}
		}
		h.audit(r, storeID, details, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"active": active,
		})
	}
}

// Screenshot handles GET /api/v1/admin/themes/{code}/screenshot.
func (h *ThemesAdminHandler) Screenshot() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimSpace(r.PathValue("code"))
		path, err := h.catalog.ScreenshotPath(r.Context(), code)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=60")
		http.ServeFile(w, r, path)
	}
}

func themeEntryJSON(e domtheme.CatalogEntry) themeCatalogJSON {
	return themeCatalogJSON{
		Code:          e.Code,
		Name:          e.Name,
		Parent:        e.Parent,
		HasScreenshot: e.HasScreenshot,
	}
}
