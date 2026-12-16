package admin

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxOrderFilterRunes caps the order and customer filters (an email is at
// most 254 characters).
const maxOrderFilterRunes = 254

// WithGrid adds the order grid (order and customer search, status and
// payment status, sort, a total, and the customer and payment on each
// row) to List (PR-1918d).
func (h *OrderAdminHandler) WithGrid(grid order.GridReader) *OrderAdminHandler {
	if grid == nil {
		panic("http: order grid must not be nil")
	}
	h.grid = grid
	return h
}

// orderGridResponse is the order JSON plus the grid's columns.
type orderGridResponse struct {
	storefront.OrderResponse
	CustomerName  string `json:"customer_name"`
	CustomerEmail string `json:"customer_email"`
	PaymentStatus string `json:"payment_status"`
}

func (h *OrderAdminHandler) logList(r *http.Request, details map[string]interface{}, err error) {
	entry := admin.AuditEntry{AdminID: h.getAdminID(r), Action: admin.AuditOrderList, ResourceType: "orders", Result: "success", Details: mergeAuditDetails(details, adminScopeDetailsFromRequest(r))}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}

// parseOrderGridFilter reads order, customer, status, payment_status and
// sort.
func parseOrderGridFilter(r *http.Request, offset, limit int) (order.GridFilter, error) {
	q := r.URL.Query()
	f := order.GridFilter{Offset: offset, Limit: limit}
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
		st := order.OrderStatus(v)
		switch st {
		case order.OrderStatusPending, order.OrderStatusConfirmed, order.OrderStatusPaid, order.OrderStatusCancelled, order.OrderStatusFailed:
			f.Status = st
		default:
			return f, apperror.Validation("status must be pending, confirmed, paid, cancelled or failed")
		}
	}
	if v := strings.TrimSpace(q.Get("payment_status")); v != "" {
		if !payment.PaymentStatus(v).IsValid() {
			return f, apperror.Validation("payment_status must be pending, completed, failed or refunded")
		}
		f.PaymentStatus = v
	}
	sortBy, desc, err := order.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader. The audit records whether a
// customer was searched, never the searched text.
func (h *OrderAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	details := map[string]interface{}{"offset": offset, "limit": limit}
	f, err := parseOrderGridFilter(r, offset, limit)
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
	if f.PaymentStatus != "" {
		details["payment_status"] = f.PaymentStatus
	}
	details["sort"] = strings.TrimSpace(r.URL.Query().Get("sort"))

	rows, err := h.grid.ListOrderGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountOrderGrid(r.Context(), f)
	}
	if err != nil {
		h.logList(r, details, err)
		httpshared.JSONError(w, apperror.Internal("order list failed"))
		return
	}
	out := make([]orderGridResponse, 0, len(rows))
	for i := range rows {
		resp, err := storefront.ToOrderResponse(r.Context(), h.extensions, &rows[i].Order)
		if err != nil {
			h.logList(r, details, err)
			httpshared.JSONError(w, extensionapp.MapValueError(err))
			return
		}
		out = append(out, orderGridResponse{OrderResponse: resp, CustomerName: rows[i].CustomerName, CustomerEmail: rows[i].CustomerEmail, PaymentStatus: rows[i].PaymentStatus})
	}
	details["count"] = len(out)
	h.logList(r, details, nil)
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"orders": out,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}
