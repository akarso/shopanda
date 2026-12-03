package admin

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/admin"
	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// WithConfigurableVariantBindings wires list and replace for variant combinations.
// Left unset, those routes return 500.
func (h *ProductCompositionAdminHandler) WithConfigurableVariantBindings(svc *catalogApp.ConfigurableVariantBindingService) *ProductCompositionAdminHandler {
	h.bindings = svc
	return h
}

type configurableSelectionDTO struct {
	OptionCode string `json:"option_code"`
	ValueCode  string `json:"value_code"`
}

type configurableBindingDTO struct {
	VariantID  string                     `json:"variant_id"`
	Selections []configurableSelectionDTO `json:"selections"`
}

type replaceConfigurableBindingsRequest struct {
	// Bindings is required. A missing or null field is 422. An empty array clears.
	Bindings *[]configurableBindingDTO `json:"bindings"`
}

// ListConfigurableVariantBindings handles GET /api/v1/admin/products/{id}/configurable-variant-bindings.
func (h *ProductCompositionAdminHandler) ListConfigurableVariantBindings() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parentID := strings.TrimSpace(r.PathValue("id"))
		if h.bindings == nil {
			err := apperror.Internal("configurable variant bindings are not configured")
			h.audit(r, admin.AuditConfigurableBindingList, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		ctx := catalog.WithOperatorProductReadScope(r.Context())
		rows, err := h.bindings.List(ctx, parentID)
		if err != nil {
			h.audit(r, admin.AuditConfigurableBindingList, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, admin.AuditConfigurableBindingList, parentID, map[string]interface{}{"count": len(rows)}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"bindings": configurableBindingDTOs(rows)})
	}
}

// ReplaceConfigurableVariantBindings handles PUT /api/v1/admin/products/{id}/configurable-variant-bindings.
func (h *ProductCompositionAdminHandler) ReplaceConfigurableVariantBindings() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parentID := strings.TrimSpace(r.PathValue("id"))
		if h.bindings == nil {
			err := apperror.Internal("configurable variant bindings are not configured")
			h.audit(r, admin.AuditConfigurableBindingReplace, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		var req replaceConfigurableBindingsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			err = apperror.Validation("invalid request body")
			h.audit(r, admin.AuditConfigurableBindingReplace, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if req.Bindings == nil {
			err := apperror.Validation("bindings is required")
			h.audit(r, admin.AuditConfigurableBindingReplace, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		ctx := catalog.WithOperatorProductReadScope(r.Context())
		saved, err := h.bindings.Replace(ctx, parentID, configurableBindingsFromDTO(*req.Bindings))
		if err != nil {
			h.audit(r, admin.AuditConfigurableBindingReplace, parentID, map[string]interface{}{"count": len(*req.Bindings)}, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, admin.AuditConfigurableBindingReplace, parentID, map[string]interface{}{"count": len(saved)}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"bindings": configurableBindingDTOs(saved)})
	}
}

func configurableBindingsFromDTO(in []configurableBindingDTO) []catalog.ConfigurableVariantBinding {
	out := make([]catalog.ConfigurableVariantBinding, 0, len(in))
	for _, row := range in {
		selections := make([]catalog.ConfigurableSelection, 0, len(row.Selections))
		for _, sel := range row.Selections {
			selections = append(selections, catalog.ConfigurableSelection{
				OptionCode: sel.OptionCode,
				ValueCode:  sel.ValueCode,
			})
		}
		out = append(out, catalog.ConfigurableVariantBinding{
			VariantID:  row.VariantID,
			Selections: selections,
		})
	}
	return out
}

func configurableBindingDTOs(rows []catalog.ConfigurableVariantBinding) []configurableBindingDTO {
	out := make([]configurableBindingDTO, 0, len(rows))
	for _, row := range rows {
		selections := make([]configurableSelectionDTO, 0, len(row.Selections))
		for _, sel := range row.Selections {
			selections = append(selections, configurableSelectionDTO{
				OptionCode: sel.OptionCode,
				ValueCode:  sel.ValueCode,
			})
		}
		out = append(out, configurableBindingDTO{VariantID: row.VariantID, Selections: selections})
	}
	return out
}
