package admin

import (
	"context"
	"net/http"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
)

const productFormName = "product.form"

// SchemaHandler serves admin schema endpoints.
type SchemaHandler struct {
	registry  *admin.Registry
	attrStore *adminApp.AttributeStore
}

// NewSchemaHandler creates a SchemaHandler.
func NewSchemaHandler(registry *admin.Registry, attrStore *adminApp.AttributeStore) *SchemaHandler {
	return &SchemaHandler{registry: registry, attrStore: attrStore}
}

// --- JSON-safe response DTOs ---

type optionDTO struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type fieldDTO struct {
	Name     string                 `json:"name"`
	Type     string                 `json:"type"`
	Label    string                 `json:"label"`
	Required bool                   `json:"required,omitempty"`
	Default  interface{}            `json:"default,omitempty"`
	Options  []optionDTO            `json:"options,omitempty"`
	Meta     map[string]interface{} `json:"meta,omitempty"`
}

type formSectionDTO struct {
	ID    string                 `json:"id"`
	Title string                 `json:"title"`
	Types []string               `json:"types"` // always present; empty array = always visible
	Meta  map[string]interface{} `json:"meta,omitempty"`
}

type formDTO struct {
	Name     string           `json:"name"`
	Fields   []fieldDTO       `json:"fields"`
	Sections []formSectionDTO `json:"sections,omitempty"`
}

type columnDTO struct {
	Name  string                 `json:"name"`
	Label string                 `json:"label"`
	Meta  map[string]interface{} `json:"meta,omitempty"`
}

type actionDTO struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

type gridDTO struct {
	Name    string      `json:"name"`
	Columns []columnDTO `json:"columns"`
	Actions []actionDTO `json:"actions,omitempty"`
}

// GetForm handles GET /api/v1/admin/forms/{name}.
func (h *SchemaHandler) GetForm() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if name == "" {
			httpshared.JSONError(w, apperror.Validation("form name is required"))
			return
		}

		form, ok := h.registry.Form(name)
		if !ok {
			httpshared.JSONError(w, apperror.NotFound("form not found"))
			return
		}

		if perm, hasPerm := h.registry.FormPermission(name); hasPerm {
			id := auth.IdentityFrom(r.Context())
			if id.IsGuest() {
				httpshared.JSONError(w, apperror.Unauthorized("authentication required"))
				return
			}
			if !rbac.HasPermission(id.Role, perm) {
				httpshared.JSONError(w, apperror.Forbidden("insufficient permissions"))
				return
			}
		}

		if name == productFormName {
			var err error
			form, err = h.mergeProductAttributeFields(r.Context(), form)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"form": toFormDTO(form),
		})
	}
}

// GetGrid handles GET /api/v1/admin/grids/{name}.
func (h *SchemaHandler) GetGrid() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if name == "" {
			httpshared.JSONError(w, apperror.Validation("grid name is required"))
			return
		}

		grid, ok := h.registry.Grid(name)
		if !ok {
			httpshared.JSONError(w, apperror.NotFound("grid not found"))
			return
		}

		if perm, hasPerm := h.registry.GridPermission(name); hasPerm {
			id := auth.IdentityFrom(r.Context())
			if id.IsGuest() {
				httpshared.JSONError(w, apperror.Unauthorized("authentication required"))
				return
			}
			if !rbac.HasPermission(id.Role, perm) {
				httpshared.JSONError(w, apperror.Forbidden("insufficient permissions"))
				return
			}
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"grid": toGridDTO(grid),
		})
	}
}

func toFormDTO(f admin.Form) formDTO {
	fields := make([]fieldDTO, len(f.Fields))
	for i, fld := range f.Fields {
		var opts []optionDTO
		if len(fld.Options) > 0 {
			opts = make([]optionDTO, len(fld.Options))
			for j, o := range fld.Options {
				opts[j] = optionDTO{Label: o.Label, Value: o.Value}
			}
		}
		fields[i] = fieldDTO{
			Name:     fld.Name,
			Type:     fld.Type,
			Label:    fld.Label,
			Required: fld.Required,
			Default:  fld.Default,
			Options:  opts,
			Meta:     fld.Meta,
		}
	}
	var sections []formSectionDTO
	if len(f.Sections) > 0 {
		sections = make([]formSectionDTO, len(f.Sections))
		for i, s := range f.Sections {
			types := []string{}
			if len(s.Types) > 0 {
				types = make([]string, len(s.Types))
				copy(types, s.Types)
			}
			sections[i] = formSectionDTO{
				ID:    s.ID,
				Title: s.Title,
				Types: types, // always [] so clients see empty = always visible
				Meta:  s.Meta,
			}
		}
	}
	return formDTO{Name: f.Name, Fields: fields, Sections: sections}
}

func toGridDTO(g admin.Grid) gridDTO {
	cols := make([]columnDTO, len(g.Columns))
	for i, c := range g.Columns {
		cols[i] = columnDTO{Name: c.Name, Label: c.Label, Meta: c.Meta}
	}
	var acts []actionDTO
	if len(g.Actions) > 0 {
		acts = make([]actionDTO, len(g.Actions))
		for i, a := range g.Actions {
			acts[i] = actionDTO{Name: a.Name, Label: a.Label}
		}
	}
	return gridDTO{Name: g.Name, Columns: cols, Actions: acts}
}

// mergeProductAttributeFields appends one form field per attribute. Fields
// follow attribute groups (groups by code, attributes in group order): the
// groups on every product first, then the groups a product chooses
// (PR-2157). An attribute in several groups shows under the first, so one
// in a group on every product always shows. Ungrouped attributes come
// last. Meta tells the admin UI which group section a field belongs to
// (PR-1993) and whether a product chooses that group.
func (h *SchemaHandler) mergeProductAttributeFields(ctx context.Context, form admin.Form) (admin.Form, error) {
	if h.attrStore == nil {
		return form, nil
	}
	attrs, err := h.attrStore.ListAttributes(ctx, "")
	if err != nil {
		return admin.Form{}, storeAPIError(err)
	}
	groups, err := h.attrStore.ListGroups(ctx)
	if err != nil {
		return admin.Form{}, storeAPIError(err)
	}
	byCode := make(map[string]catalog.Attribute, len(attrs))
	for _, attr := range attrs {
		byCode[attr.Code] = attr
	}
	placed := make(map[string]bool, len(attrs))
	appendField := func(attr catalog.Attribute, group *catalog.AttributeGroup) error {
		field, err := adminApp.AttributeToFormField(attr)
		if err != nil {
			return apperror.Wrap(apperror.CodeInternal, "attribute form field mapping failed", err)
		}
		meta := make(map[string]interface{}, len(field.Meta)+4)
		for k, v := range field.Meta {
			meta[k] = v
		}
		meta["attribute"] = true
		if group != nil {
			meta["attribute_group"] = group.Code
			meta["attribute_group_label"] = group.Label
			meta["attribute_group_hidden"] = group.Hidden
			meta["attribute_group_per_product"] = group.PerProduct
		}
		field.Meta = meta
		form.Fields = append(form.Fields, field)
		placed[attr.Code] = true
		return nil
	}
	for _, perProduct := range []bool{false, true} {
		for i := range groups {
			if groups[i].PerProduct != perProduct {
				continue
			}
			for _, code := range groups[i].Attributes {
				attr, ok := byCode[code]
				if !ok || placed[code] {
					continue
				}
				if err := appendField(attr, &groups[i]); err != nil {
					return admin.Form{}, err
				}
			}
		}
	}
	for _, attr := range attrs {
		if placed[attr.Code] {
			continue
		}
		if err := appendField(attr, nil); err != nil {
			return admin.Form{}, err
		}
	}
	return form, nil
}
