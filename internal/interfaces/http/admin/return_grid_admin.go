package admin

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// WithGrid adds the returns grid (order and customer email search, status,
// sort, a total, and the customer's email on each row) to List
// (PR-1918d2).
func (h *ReturnAdminHandler) WithGrid(grid domainReturns.GridReader) *ReturnAdminHandler {
	if grid == nil {
		panic("http: return grid must not be nil")
	}
	h.grid = grid
	return h
}

// returnGridResponse is the return JSON plus the customer's email.
type returnGridResponse struct {
	storefront.ReturnResponse
	CustomerEmail string `json:"customer_email"`
}

func (h *ReturnAdminHandler) logList(r *http.Request, details map[string]interface{}, err error) {
	entry := admin.AuditEntry{AdminID: adminIDFromRequest(r), Action: admin.AuditReturnList, ResourceType: "returns", Result: "success", Details: mergeAuditDetails(details, adminScopeDetailsFromRequest(r))}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}

// parseReturnGridFilter reads order, customer, status and sort.
func parseReturnGridFilter(r *http.Request, offset, limit int) (domainReturns.GridFilter, error) {
	q := r.URL.Query()
	f := domainReturns.GridFilter{Offset: offset, Limit: limit}
	for _, t := range []struct {
		key  string
		dest *string
	}{{"order", &f.Order}, {"customer", &f.Customer}} {
		*t.dest = strings.TrimSpace(q.Get(t.key))
		if utf8.RuneCountInString(*t.dest) > maxOrderFilterRunes {
			return f, apperror.Validation(fmt.Sprintf("%s must be at most %d characters", t.key, maxOrderFilterRunes))
		}
	}
	if v := strings.TrimSpace(q.Get("status")); v != "" {
		if !domainReturns.Status(v).IsValid() {
			return f, apperror.Validation("status must be requested, approved, received, refunded, rejected or cancelled")
		}
		f.Status = domainReturns.Status(v)
	}
	oldest, err := domainReturns.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Oldest = oldest
	return f, nil
}

// listGrid serves List with the grid reader. The audit records whether a
// customer was searched, never the searched text.
func (h *ReturnAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	details := map[string]interface{}{"offset": offset, "limit": limit}
	f, err := parseReturnGridFilter(r, offset, limit)
	if err != nil {
		h.logList(r, details, err)
		httpshared.JSONError(w, err)
		return
	}
	details["customer_filter"] = f.Customer != ""
	if f.Order != "" {
		details["order"] = f.Order
	}
	if f.Status != "" {
		details["status"] = string(f.Status)
	}
	details["oldest"] = f.Oldest

	rows, err := h.grid.ListReturnGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountReturnGrid(r.Context(), f)
	}
	if err != nil {
		h.logList(r, details, err)
		httpshared.JSONError(w, apperror.Internal("return list failed"))
		return
	}
	out := make([]returnGridResponse, 0, len(rows))
	for i := range rows {
		out = append(out, returnGridResponse{ReturnResponse: storefront.ToReturnResponse(&rows[i].Return), CustomerEmail: rows[i].CustomerEmail})
	}
	details["count"] = len(out)
	h.logList(r, details, nil)
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"returns": out,
		"total":   total,
		"offset":  offset,
		"limit":   limit,
	})
}
