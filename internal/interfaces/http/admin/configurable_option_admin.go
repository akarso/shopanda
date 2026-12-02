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

// WithConfigurableOptions wires the admin list/replace endpoints.
// Left unset, those routes return 500.
func (h *ProductCompositionAdminHandler) WithConfigurableOptions(svc *catalogApp.ConfigurableOptionService) *ProductCompositionAdminHandler {
	h.configurable = svc
	return h
}

type configurableOptionValueDTO struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type configurableOptionDTO struct {
	Code   string                       `json:"code"`
	Label  string                       `json:"label"`
	Values []configurableOptionValueDTO `json:"values"`
}

type replaceConfigurableOptionsRequest struct {
	// Options is required. A missing or null field is 422. An empty array clears.
	// Codes are the only identity in this payload. Row ids are not accepted or returned.
	Options *[]configurableOptionDTO `json:"options"`
}

// ListConfigurableOptions handles GET /api/v1/admin/products/{id}/configurable-options.
func (h *ProductCompositionAdminHandler) ListConfigurableOptions() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parentID := strings.TrimSpace(r.PathValue("id"))
		if h.configurable == nil {
			err := apperror.Internal("configurable options are not configured")
			h.audit(r, admin.AuditConfigurableOptionList, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		ctx := catalog.WithOperatorProductReadScope(r.Context())
		rows, err := h.configurable.List(ctx, parentID)
		if err != nil {
			h.audit(r, admin.AuditConfigurableOptionList, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, admin.AuditConfigurableOptionList, parentID, map[string]interface{}{"count": len(rows)}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"options": configurableOptionDTOs(rows)})
	}
}

// ReplaceConfigurableOptions handles PUT /api/v1/admin/products/{id}/configurable-options.
// options is required. An empty array clears the set. Omitting the field does not.
// The response identifies options by code. Row ids are not part of this contract.
func (h *ProductCompositionAdminHandler) ReplaceConfigurableOptions() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parentID := strings.TrimSpace(r.PathValue("id"))
		if h.configurable == nil {
			err := apperror.Internal("configurable options are not configured")
			h.audit(r, admin.AuditConfigurableOptionReplace, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		var req replaceConfigurableOptionsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			err = apperror.Validation("invalid request body")
			h.audit(r, admin.AuditConfigurableOptionReplace, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if req.Options == nil {
			err := apperror.Validation("options is required")
			h.audit(r, admin.AuditConfigurableOptionReplace, parentID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		ctx := catalog.WithOperatorProductReadScope(r.Context())
		saved, err := h.configurable.Replace(ctx, parentID, configurableOptionSpecs(*req.Options))
		if err != nil {
			h.audit(r, admin.AuditConfigurableOptionReplace, parentID, map[string]interface{}{"count": len(*req.Options)}, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, admin.AuditConfigurableOptionReplace, parentID, map[string]interface{}{"count": len(saved)}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"options": configurableOptionDTOs(saved)})
	}
}

func configurableOptionSpecs(in []configurableOptionDTO) []catalog.ConfigurableOptionSpec {
	out := make([]catalog.ConfigurableOptionSpec, 0, len(in))
	for _, option := range in {
		values := make([]catalog.ConfigurableOptionValueSpec, 0, len(option.Values))
		for _, value := range option.Values {
			values = append(values, catalog.ConfigurableOptionValueSpec{Code: value.Code, Label: value.Label})
		}
		out = append(out, catalog.ConfigurableOptionSpec{Code: option.Code, Label: option.Label, Values: values})
	}
	return out
}

func configurableOptionDTOs(rows []catalog.ConfigurableOption) []configurableOptionDTO {
	out := make([]configurableOptionDTO, 0, len(rows))
	for _, option := range rows {
		values := make([]configurableOptionValueDTO, 0, len(option.Values))
		for _, value := range option.Values {
			values = append(values, configurableOptionValueDTO{Code: value.Code, Label: value.Label})
		}
		out = append(out, configurableOptionDTO{Code: option.Code, Label: option.Label, Values: values})
	}
	return out
}
