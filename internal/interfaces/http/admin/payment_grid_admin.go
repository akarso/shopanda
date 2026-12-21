package admin

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/payment"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// WithGrid adds the transactions grid (order, provider ref and method
// search, status, sort and a total) to List (PR-1918d3). List with
// order_id still returns that order's payment.
func (h *PaymentAdminHandler) WithGrid(grid payment.GridReader) *PaymentAdminHandler {
	if grid == nil {
		panic("http: payment grid must not be nil")
	}
	h.grid = grid
	return h
}

func (h *PaymentAdminHandler) logList(r *http.Request, details map[string]interface{}, err error) {
	entry := admin.AuditEntry{AdminID: adminIDFromRequest(r), Action: admin.AuditPaymentList, ResourceType: "payments", Result: "success", Details: mergeAuditDetails(details, adminScopeDetailsFromRequest(r))}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}

// parsePaymentGridFilter reads order, provider_ref, method, status and
// sort.
func parsePaymentGridFilter(r *http.Request, offset, limit int) (payment.GridFilter, error) {
	q := r.URL.Query()
	f := payment.GridFilter{Offset: offset, Limit: limit}
	for _, t := range []struct {
		key  string
		dest *string
	}{{"order", &f.Order}, {"provider_ref", &f.ProviderRef}, {"method", &f.Method}} {
		*t.dest = strings.TrimSpace(q.Get(t.key))
		if utf8.RuneCountInString(*t.dest) > maxOrderFilterRunes {
			return f, apperror.Validation(fmt.Sprintf("%s must be at most %d characters", t.key, maxOrderFilterRunes))
		}
	}
	if v := strings.TrimSpace(q.Get("status")); v != "" {
		if !payment.PaymentStatus(v).IsValid() {
			return f, apperror.Validation("status must be pending, completed, failed or refunded")
		}
		f.Status = payment.PaymentStatus(v)
	}
	sortBy, desc, err := payment.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader.
func (h *PaymentAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	details := map[string]interface{}{"offset": offset, "limit": limit}
	f, err := parsePaymentGridFilter(r, offset, limit)
	if err != nil {
		h.logList(r, details, err)
		httpshared.JSONError(w, err)
		return
	}
	for k, v := range map[string]string{"order": f.Order, "provider_ref": f.ProviderRef, "method": f.Method, "status": string(f.Status)} {
		if v != "" {
			details[k] = v
		}
	}
	details["sort"] = strings.TrimSpace(r.URL.Query().Get("sort"))

	list, err := h.grid.ListPaymentGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountPaymentGrid(r.Context(), f)
	}
	if err != nil {
		h.logList(r, details, err)
		httpshared.JSONError(w, apperror.Internal("payment list failed"))
		return
	}
	details["count"] = len(list)
	h.logList(r, details, nil)
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"payments": toPaymentResponses(list),
		"total":    total,
		"offset":   offset,
		"limit":    limit,
	})
}
