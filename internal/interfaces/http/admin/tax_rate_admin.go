package admin

import (
	"encoding/json"
	"net/http"
	"strings"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/tax"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// TaxRateAdminHandler serves Settings → Tax (settings.read / settings.write).
type TaxRateAdminHandler struct {
	svc     *taxapp.Service
	auditor *adminapp.Auditor
}

// NewTaxRateAdminHandler creates a handler with a default auditor.
func NewTaxRateAdminHandler(svc *taxapp.Service) *TaxRateAdminHandler {
	return NewTaxRateAdminHandlerWithAuditor(svc, adminapp.NewAuditor(logger.New("info")))
}

// NewTaxRateAdminHandlerWithAuditor creates a handler with a custom auditor.
func NewTaxRateAdminHandlerWithAuditor(svc *taxapp.Service, auditor *adminapp.Auditor) *TaxRateAdminHandler {
	if svc == nil {
		panic("TaxRateAdminHandler: nil service")
	}
	if auditor == nil {
		panic("TaxRateAdminHandler: nil auditor")
	}
	return &TaxRateAdminHandler{svc: svc, auditor: auditor}
}

type taxRateDTO struct {
	ID      string `json:"id"`
	Country string `json:"country"`
	Class   string `json:"class"`
	StoreID string `json:"store_id"`
	Rate    int    `json:"rate"`
}

type taxRateListResponse struct {
	Rates []taxRateDTO `json:"rates"`
}

type saveTaxRateRequest struct {
	Country string `json:"country"`
	Class   string `json:"class"`
	StoreID string `json:"store_id"`
	Rate    *int   `json:"rate"`
}

func taxRateToDTO(row tax.TaxRate) taxRateDTO {
	return taxRateDTO{ID: row.ID, Country: row.Country, Class: row.Class, StoreID: row.StoreID, Rate: row.Rate}
}

func (h *TaxRateAdminHandler) audit(r *http.Request, action adminapp.AuditAction, resourceID string, details map[string]interface{}, err error) {
	merged := mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r))
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "tax_rate",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

// List handles GET /api/v1/admin/tax-rates.
func (h *TaxRateAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := h.svc.List(r.Context())
		if err != nil {
			h.audit(r, adminapp.AuditTaxRateList, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		out := make([]taxRateDTO, 0, len(rows))
		for _, row := range rows {
			out = append(out, taxRateToDTO(row))
		}
		h.audit(r, adminapp.AuditTaxRateList, "", map[string]interface{}{"count": len(out)}, nil)
		httpshared.JSON(w, http.StatusOK, taxRateListResponse{Rates: out})
	}
}

// Save handles PUT /api/v1/admin/tax-rates.
func (h *TaxRateAdminHandler) Save() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveTaxRateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			err = apperror.Validation("invalid tax rate body")
			h.audit(r, adminapp.AuditTaxRateSave, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if req.Rate == nil {
			err := apperror.Validation("tax rate is required")
			h.audit(r, adminapp.AuditTaxRateSave, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		row, err := h.svc.Save(r.Context(), req.Country, req.Class, req.StoreID, *req.Rate)
		resourceID := strings.ToUpper(strings.TrimSpace(req.Country)) + "/" + strings.TrimSpace(req.Class) + "/" + strings.TrimSpace(req.StoreID)
		if err != nil {
			h.audit(r, adminapp.AuditTaxRateSave, resourceID, map[string]interface{}{"rate": *req.Rate}, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, adminapp.AuditTaxRateSave, row.ID, map[string]interface{}{
			"country":  row.Country,
			"class":    row.Class,
			"store_id": row.StoreID,
			"rate":     row.Rate,
		}, nil)
		httpshared.JSON(w, http.StatusOK, taxRateToDTO(row))
	}
}
