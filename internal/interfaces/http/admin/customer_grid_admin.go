package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/customer"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxCustomerFilterRunes caps the name and email filters.
const maxCustomerFilterRunes = 100

// maxCustomerBatchBodyBytes fits customer.MaxCustomerBatch ids with room.
const maxCustomerBatchBodyBytes = 64 << 10

// WithGrid adds the customer grid (name, email and sort filters, a total)
// and the batch change (PR-1997b).
func (h *CustomerAdminHandler) WithGrid(grid customer.CustomerGridReader, batch *admin.CustomerBatch) *CustomerAdminHandler {
	if grid == nil || batch == nil {
		panic("http: customer grid and batch must not be nil")
	}
	h.grid = grid
	h.batch = batch
	return h
}

func (h *CustomerAdminHandler) logRead(r *http.Request, details map[string]interface{}, err error) {
	entry := admin.AuditEntry{AdminID: adminIDFromRequest(r), Action: admin.AuditCustomerRead, ResourceType: "customers", Result: "success", Details: details}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}

// listGrid serves List with the grid reader.
func (h *CustomerAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int, details map[string]interface{}) {
	q := r.URL.Query()
	filter := customer.CustomerGridFilter{Offset: offset, Limit: limit}
	refuse := func(err error) {
		verr := apperror.Validation(err.Error())
		h.logRead(r, details, verr)
		httpshared.JSONError(w, verr)
	}
	for _, f := range []struct {
		key  string
		dest *string
	}{{"name", &filter.Name}, {"email", &filter.Email}} {
		v := strings.TrimSpace(q.Get(f.key))
		if utf8.RuneCountInString(v) > maxCustomerFilterRunes {
			refuse(fmt.Errorf("%s must be at most %d characters", f.key, maxCustomerFilterRunes))
			return
		}
		*f.dest = v
		if v != "" {
			details[f.key] = v
		}
	}
	sortBy, desc, err := customer.ParseCustomerSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		refuse(err)
		return
	}
	filter.Sort, filter.Desc = sortBy, desc
	details["sort"] = strings.TrimSpace(q.Get("sort"))

	customers, err := h.grid.ListCustomerGrid(r.Context(), filter)
	if err == nil {
		var total int
		total, err = h.grid.CountCustomerGrid(r.Context(), filter)
		if err == nil {
			out := make([]customerAdminResponse, 0, len(customers))
			for i := range customers {
				out = append(out, toCustomerAdminResponse(&customers[i]))
			}
			details["count"] = len(out)
			h.logRead(r, details, nil)
			httpshared.JSON(w, http.StatusOK, map[string]interface{}{"customers": out, "total": total})
			return
		}
	}
	h.logRead(r, details, err)
	httpshared.JSONError(w, apperror.Internal("customer list failed"))
}

type customerBatchRequest struct {
	CustomerIDs []string `json:"customer_ids"`
	Changes     struct {
		Status        *string `json:"status"`
		EmailVerified *bool   `json:"email_verified"`
	} `json:"changes"`
}

// Batch handles POST /api/v1/admin/customers/batch (PR-1997b): set status
// and/or email verification on many customers, all or nothing. Disabling
// ends the customers' sessions. Admin-role accounts and unknown ids are
// refused (422, error.details.rows). Customers already in the target state
// are counted as unchanged. One audit entry.
func (h *CustomerAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := fullAdminScopeDetailsFromRequest(r)
		audit := func(err error) {
			entry := admin.AuditEntry{AdminID: adminIDFromRequest(r), Action: admin.AuditCustomerBatchUpdate, ResourceType: "customers", Result: "success", Details: details}
			if err != nil {
				entry.Result = "error"
				entry.Error = err.Error()
			}
			h.auditor.LogAction(r.Context(), entry)
		}
		if h.batch == nil {
			err := apperror.Internal("customer admin: batch change is not configured")
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		var req customerBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCustomerBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		var changes customer.CustomerBatchChanges
		var fields []string
		if req.Changes.Status != nil {
			st := customer.Status(*req.Changes.Status)
			changes.Status = &st
			fields = append(fields, "status")
			details["status"] = *req.Changes.Status
		}
		if req.Changes.EmailVerified != nil {
			changes.EmailVerified = req.Changes.EmailVerified
			fields = append(fields, "email_verified")
			details["email_verified"] = *req.Changes.EmailVerified
		}
		details["fields"] = fields
		details["count"] = len(req.CustomerIDs)

		res, err := h.batch.Apply(r.Context(), req.CustomerIDs, changes)
		if err != nil {
			var refused *customer.CustomerBatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				ids := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"customer_id": row.CustomerID, "message": row.Message})
					ids = append(ids, row.CustomerID)
				}
				details["refused_customer_ids"] = ids
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		changed := nonNilIDs(res.Changed)
		details["changed_customer_ids"] = changed
		details["unchanged"] = len(res.Unchanged)
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"changed":              len(res.Changed),
			"unchanged":            len(res.Unchanged),
			"changed_customer_ids": changed,
		})
	}
}

func nonNilIDs(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}
