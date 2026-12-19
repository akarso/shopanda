package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// MenuAdminHandler serves menu write endpoints.
type MenuAdminHandler struct {
	menus     cms.MenuRepository
	auditor   *admin.Auditor
	afterSave func(ctx context.Context, code string) error
}

// NewMenuAdminHandler creates a MenuAdminHandler.
func NewMenuAdminHandler(menus cms.MenuRepository, auditor *admin.Auditor) *MenuAdminHandler {
	if menus == nil {
		panic("MenuAdminHandler: menus repository must not be nil")
	}
	if auditor == nil {
		panic("MenuAdminHandler: auditor must not be nil")
	}
	return &MenuAdminHandler{menus: menus, auditor: auditor}
}

// WithAfterSave runs after Save commits and before the follow-up read.
// A non-nil error fails the request so a committed replace is not reported
// as success while the previous footer is still cached.
func (h *MenuAdminHandler) WithAfterSave(fn func(ctx context.Context, code string) error) *MenuAdminHandler {
	if h != nil {
		h.afterSave = fn
	}
	return h
}

type adminMenuSummaryResponse struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Title     string `json:"title"`
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type adminMenuItemResponse struct {
	ID         string `json:"id"`
	ParentID   string `json:"parent_id"`
	Label      string `json:"label"`
	LinkType   string `json:"link_type"`
	LinkTarget string `json:"link_target"`
	Position   int    `json:"position"`
	IsActive   bool   `json:"is_active"`
	// ShowCategoryTree lists categories under the item on the storefront: a
	// category item's subcategories, or every category for the Categories
	// link (/categories, PR-2154).
	ShowCategoryTree bool `json:"show_category_tree"`
}

type adminMenuDetailResponse struct {
	adminMenuSummaryResponse
	Items []adminMenuItemResponse `json:"items"`
}

type updateMenuRequest struct {
	Title    string                  `json:"title"`
	IsActive *bool                   `json:"is_active"`
	Items    []updateMenuItemRequest `json:"items"`
}

type updateMenuItemRequest struct {
	ID         string `json:"id"`
	ParentID   string `json:"parent_id"`
	Label      string `json:"label"`
	LinkType   string `json:"link_type"`
	LinkTarget string `json:"link_target"`
	Position   int    `json:"position"`
	IsActive   *bool  `json:"is_active"`
	// ShowCategoryTree is ignored for items other than category links and the
	// Categories link. With it on, nothing may be nested under the item.
	ShowCategoryTree bool `json:"show_category_tree"`
}

func toAdminMenuSummary(m *cms.Menu) adminMenuSummaryResponse {
	return adminMenuSummaryResponse{
		ID:        m.ID(),
		Code:      m.Code(),
		Title:     m.Title(),
		IsActive:  m.IsActive(),
		CreatedAt: m.CreatedAt().UTC().Format(time.RFC3339),
		UpdatedAt: m.UpdatedAt().UTC().Format(time.RFC3339),
	}
}

func toAdminMenuDetail(data *cms.MenuWithItems) adminMenuDetailResponse {
	resp := adminMenuDetailResponse{
		adminMenuSummaryResponse: toAdminMenuSummary(data.Menu),
		Items:                    make([]adminMenuItemResponse, 0, len(data.Items)),
	}
	for _, item := range data.Items {
		resp.Items = append(resp.Items, adminMenuItemResponse{
			ID:         item.ID(),
			ParentID:   item.ParentID(),
			Label:      item.Label(),
			LinkType:   string(item.LinkType()),
			LinkTarget: item.LinkTarget(),
			Position:   item.Position(),
			IsActive:   item.IsActive(),
			// Only category items can carry it.
			ShowCategoryTree: item.ShowCategoryTree(),
		})
	}
	return resp
}

func (h *MenuAdminHandler) audit(r *http.Request, action admin.AuditAction, resourceID string, details map[string]interface{}, err error) {
	merged := mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r))
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "menu",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

// List handles GET /api/v1/admin/menus.
func (h *MenuAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		menus, err := h.menus.List(r.Context())
		if err != nil {
			h.audit(r, admin.AuditMenuRead, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		result := make([]adminMenuSummaryResponse, 0, len(menus))
		for _, menu := range menus {
			result = append(result, toAdminMenuSummary(menu))
		}
		h.audit(r, admin.AuditMenuRead, "", map[string]interface{}{"count": len(result)}, nil)
		httpshared.JSON(w, http.StatusOK, result)
	}
}

// Get handles GET /api/v1/admin/menus/{id}.
func (h *MenuAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		menuID := r.PathValue("id")
		if menuID == "" {
			httpshared.JSONError(w, apperror.Validation("menu id is required"))
			return
		}
		data, err := h.menus.FindByID(r.Context(), menuID)
		if err != nil {
			h.audit(r, admin.AuditMenuRead, menuID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if data == nil {
			h.audit(r, admin.AuditMenuRead, menuID, nil, apperror.NotFound("menu not found"))
			httpshared.JSONError(w, apperror.NotFound("menu not found"))
			return
		}
		h.audit(r, admin.AuditMenuRead, menuID, map[string]interface{}{"code": data.Menu.Code()}, nil)
		httpshared.JSON(w, http.StatusOK, toAdminMenuDetail(data))
	}
}

// assignMenuItemIDs replaces editor placeholders (new-…) with UUID v4 values
// and rewrites parent_id to match. Existing UUID v4 ids, including seeded
// ones, stay. The menu_items.id column is UUID, so a client temp id cannot
// be inserted as-is.
func assignMenuItemIDs(items []updateMenuItemRequest) {
	replaced := make(map[string]string, len(items))
	for i := range items {
		raw := strings.TrimSpace(items[i].ID)
		if id.IsValid(raw) {
			items[i].ID = raw
			continue
		}
		next := id.New()
		if raw != "" {
			replaced[raw] = next
		}
		items[i].ID = next
	}
	for i := range items {
		parent := strings.TrimSpace(items[i].ParentID)
		if next, ok := replaced[parent]; ok {
			items[i].ParentID = next
			continue
		}
		items[i].ParentID = parent
	}
}

// Update handles PUT /api/v1/admin/menus/{id}.
func (h *MenuAdminHandler) Update() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		menuID := r.PathValue("id")
		if menuID == "" {
			httpshared.JSONError(w, apperror.Validation("menu id is required"))
			return
		}

		var req updateMenuRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid JSON body"))
			return
		}

		existing, err := h.menus.FindByID(r.Context(), menuID)
		if err != nil {
			h.audit(r, admin.AuditMenuUpdate, menuID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if existing == nil {
			h.audit(r, admin.AuditMenuUpdate, menuID, nil, apperror.NotFound("menu not found"))
			httpshared.JSONError(w, apperror.NotFound("menu not found"))
			return
		}

		menu := existing.Menu
		if err := menu.SetTitle(req.Title); err != nil {
			h.audit(r, admin.AuditMenuUpdate, menuID, nil, err)
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		if req.IsActive != nil {
			menu.SetActive(*req.IsActive)
		}

		assignMenuItemIDs(req.Items)
		items := make([]*cms.MenuItem, 0, len(req.Items))
		for _, raw := range req.Items {
			itemID := raw.ID
			if itemID == "" {
				itemID = id.New()
			}
			active := true
			if raw.IsActive != nil {
				active = *raw.IsActive
			}
			item, err := cms.NewMenuItem(
				itemID,
				menu.ID(),
				raw.ParentID,
				raw.Label,
				cms.LinkType(raw.LinkType),
				raw.LinkTarget,
				raw.Position,
			)
			if err != nil {
				h.audit(r, admin.AuditMenuUpdate, menuID, nil, err)
				httpshared.JSONError(w, apperror.Validation(err.Error()))
				return
			}
			if !active {
				item = cms.NewMenuItemFromDB(
					item.ID(), item.MenuID(), item.ParentID(), item.Label(),
					item.LinkType(), item.LinkTarget(), item.Position(),
					false, item.CreatedAt(), item.UpdatedAt(),
				)
			}
			item.SetShowCategoryTree(raw.ShowCategoryTree)
			items = append(items, item)
		}
		if err := cms.ValidateMenuItems(items); err != nil {
			h.audit(r, admin.AuditMenuUpdate, menuID, nil, err)
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		data := &cms.MenuWithItems{Menu: menu, Items: items}
		if err := h.menus.Save(r.Context(), data); err != nil {
			h.audit(r, admin.AuditMenuUpdate, menuID, map[string]interface{}{"code": menu.Code()}, err)
			httpshared.JSONError(w, err)
			return
		}
		if h.afterSave != nil {
			if err := h.afterSave(context.WithoutCancel(r.Context()), menu.Code()); err != nil {
				h.audit(r, admin.AuditMenuUpdate, menuID, map[string]interface{}{"code": menu.Code()}, err)
				httpshared.JSONError(w, err)
				return
			}
		}

		saved, err := h.menus.FindByID(r.Context(), menuID)
		if err != nil {
			h.audit(r, admin.AuditMenuUpdate, menuID, map[string]interface{}{"code": menu.Code()}, err)
			httpshared.JSONError(w, err)
			return
		}
		if saved == nil {
			notFound := apperror.NotFound("menu not found")
			h.audit(r, admin.AuditMenuUpdate, menuID, map[string]interface{}{"code": menu.Code()}, notFound)
			httpshared.JSONError(w, notFound)
			return
		}
		h.audit(r, admin.AuditMenuUpdate, menuID, map[string]interface{}{
			"code":        menu.Code(),
			"items_count": len(saved.Items),
		}, nil)
		httpshared.JSON(w, http.StatusOK, toAdminMenuDetail(saved))
	}
}
