package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/tax"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

const maxTaxRateBodyBytes int64 = 1 << 16

// TaxRateAdminHandler serves Settings → Tax (settings.read / settings.write).
type TaxRateAdminHandler struct {
	svc        *taxapp.Service
	auditor    *adminapp.Auditor
	afterWrite func(ctx context.Context) error
}

// WithAfterWrite runs fn after a rate is saved or deleted, to purge cached
// storefront pages that show the rate (PR-1913h). An error from fn is
// returned to the client; the rate stays saved.
func (h *TaxRateAdminHandler) WithAfterWrite(fn func(ctx context.Context) error) *TaxRateAdminHandler {
	if h != nil {
		h.afterWrite = fn
	}
	return h
}

func (h *TaxRateAdminHandler) runAfterWrite(ctx context.Context) error {
	if h.afterWrite == nil {
		return nil
	}
	return h.afterWrite(context.WithoutCancel(ctx))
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

type taxRateNoticeDTO struct {
	Country string `json:"country"`
	StoreID string `json:"store_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type taxRateListResponse struct {
	Rates   []taxRateDTO       `json:"rates"`
	Notices []taxRateNoticeDTO `json:"notices"`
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
		rows, notices, err := h.svc.List(r.Context())
		if err != nil {
			h.audit(r, adminapp.AuditTaxRateList, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		out := make([]taxRateDTO, 0, len(rows))
		for _, row := range rows {
			out = append(out, taxRateToDTO(row))
		}
		noteOut := make([]taxRateNoticeDTO, 0, len(notices))
		for _, note := range notices {
			noteOut = append(noteOut, taxRateNoticeDTO{
				Country: note.Country,
				StoreID: note.StoreID,
				Code:    note.Code,
				Message: note.Message,
			})
		}
		h.audit(r, adminapp.AuditTaxRateList, "", map[string]interface{}{"count": len(out)}, nil)
		httpshared.JSON(w, http.StatusOK, taxRateListResponse{Rates: out, Notices: noteOut})
	}
}

// Save handles PUT /api/v1/admin/tax-rates.
func (h *TaxRateAdminHandler) Save() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := decodeTaxRateSave(w, r)
		if err != nil {
			h.audit(r, adminapp.AuditTaxRateSave, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if req.Rate == nil {
			err = apperror.Validation("tax rate is required")
			h.audit(r, adminapp.AuditTaxRateSave, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		row, err := h.svc.Save(r.Context(), req.Country, req.Class, req.StoreID, *req.Rate)
		resourceID := strings.ToUpper(strings.TrimSpace(req.Country)) + "/" + strings.ToLower(strings.TrimSpace(req.Class)) + "/" + strings.TrimSpace(req.StoreID)
		if err != nil {
			h.audit(r, adminapp.AuditTaxRateSave, resourceID, map[string]interface{}{"rate": *req.Rate}, err)
			httpshared.JSONError(w, err)
			return
		}
		details := map[string]interface{}{
			"country":  row.Country,
			"class":    row.Class,
			"store_id": row.StoreID,
			"rate":     row.Rate,
		}
		if err := h.runAfterWrite(r.Context()); err != nil {
			h.audit(r, adminapp.AuditTaxRateSave, row.ID, details, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, adminapp.AuditTaxRateSave, row.ID, details, nil)
		httpshared.JSON(w, http.StatusOK, taxRateToDTO(row))
	}
}

// Delete handles DELETE /api/v1/admin/tax-rates/{id}.
// Removing a standard row leaves the digital row.
func (h *TaxRateAdminHandler) Delete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rateID := strings.TrimSpace(r.PathValue("id"))
		if err := h.svc.Delete(r.Context(), rateID); err != nil {
			h.audit(r, adminapp.AuditTaxRateDelete, rateID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if err := h.runAfterWrite(r.Context()); err != nil {
			h.audit(r, adminapp.AuditTaxRateDelete, rateID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, adminapp.AuditTaxRateDelete, rateID, nil, nil)
		httpshared.JSON(w, http.StatusOK, map[string]string{"id": rateID})
	}
}

func decodeTaxRateSave(w http.ResponseWriter, r *http.Request) (saveTaxRateRequest, error) {
	var req saveTaxRateRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTaxRateBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return req, apperror.Validation("tax rate body is too large")
		}
		return req, apperror.Validation("invalid tax rate body")
	}
	return req, nil
}
