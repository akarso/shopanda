package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// maxBackInStockTextFilterRunes caps the customer and product filters.
const maxBackInStockTextFilterRunes = 100

// maxBackInStockBatchBodyBytes fits inventory.MaxBackInStockBatch ids.
const maxBackInStockBatchBodyBytes = 64 << 10

// BackInStockAdminHandler lists, exports and unsubscribes back-in-stock
// sign-ups for staff (PR-2114, PR-1918c2).
type BackInStockAdminHandler struct {
	grid     inventory.BackInStockGrid
	unsub    *adminapp.BackInStockUnsubscribe
	exporter *exporter.BackInStockExporter
	auditor  *adminapp.Auditor
}

// NewBackInStockAdminHandler creates a BackInStockAdminHandler.
func NewBackInStockAdminHandler(grid inventory.BackInStockGrid, unsub *adminapp.BackInStockUnsubscribe, auditor *adminapp.Auditor) *BackInStockAdminHandler {
	if grid == nil || unsub == nil {
		panic("http: back-in-stock grid and unsubscribe must not be nil")
	}
	if auditor == nil {
		panic("http: auditor must not be nil")
	}
	return &BackInStockAdminHandler{grid: grid, unsub: unsub, exporter: exporter.NewBackInStockExporter(grid), auditor: auditor}
}

type backInStockSignupJSON struct {
	ID             string     `json:"id"`
	ProductID      string     `json:"product_id"`
	ProductName    string     `json:"product_name"`
	ProductSlug    string     `json:"product_slug"`
	Email          string     `json:"email"`
	CustomerID     string     `json:"customer_id"`
	CustomerName   string     `json:"customer_name"`
	Status         string     `json:"status"`
	ConsentText    string     `json:"consent_text"`
	CreatedAt      time.Time  `json:"created_at"`
	ConfirmedAt    *time.Time `json:"confirmed_at"`
	NotifiedAt     *time.Time `json:"notified_at"`
	UnsubscribedAt *time.Time `json:"unsubscribed_at"`
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// parseBackInStockFilter reads status, email (part of the address),
// customer (part of the linked account's name), product (part of the
// product name or a SKU), product_id and sort (-created_at, the default,
// or created_at for oldest first).
func parseBackInStockFilter(r *http.Request) (inventory.BackInStockListFilter, error) {
	q := r.URL.Query()
	var f inventory.BackInStockListFilter
	switch s := inventory.SubscriptionStatus(strings.TrimSpace(q.Get("status"))); s {
	case "", inventory.SubscriptionPending, inventory.SubscriptionConfirmed, inventory.SubscriptionNotified, inventory.SubscriptionUnsubscribed:
		f.Status = s
	default:
		return f, apperror.Validation("status must be pending, confirmed, notified or unsubscribed")
	}
	f.Email = strings.ToLower(strings.TrimSpace(q.Get("email")))
	if len(f.Email) > 254 {
		return f, apperror.Validation("email is too long")
	}
	for _, t := range []struct {
		key  string
		dest *string
	}{{"customer", &f.Customer}, {"product", &f.Product}} {
		*t.dest = strings.TrimSpace(q.Get(t.key))
		if utf8.RuneCountInString(*t.dest) > maxBackInStockTextFilterRunes {
			return f, apperror.Validation(fmt.Sprintf("%s must be at most %d characters", t.key, maxBackInStockTextFilterRunes))
		}
	}
	f.ProductID = strings.TrimSpace(q.Get("product_id"))
	if f.ProductID != "" && !id.IsUUID(f.ProductID) {
		return f, apperror.Validation("product_id must be a product id")
	}
	switch strings.TrimSpace(q.Get("sort")) {
	case "", "-created_at":
	case "created_at":
		f.Oldest = true
	default:
		return f, apperror.Validation("sort must be created_at or -created_at")
	}
	return f, nil
}

// filterDetails never holds the searched address or name: the audit log
// says that one was searched, not whose.
func filterDetails(f inventory.BackInStockListFilter) map[string]interface{} {
	d := map[string]interface{}{"email_filter": f.Email != "", "customer_filter": f.Customer != ""}
	if f.Product != "" {
		d["product"] = f.Product
	}
	if f.Oldest {
		d["sort"] = "created_at"
	}
	if f.Status != "" {
		d["status"] = string(f.Status)
	}
	if f.ProductID != "" {
		d["product_id"] = f.ProductID
	}
	return d
}

func (h *BackInStockAdminHandler) audit(r *http.Request, action adminapp.AuditAction, details map[string]interface{}, err error) {
	result, errMsg := "success", ""
	if err != nil {
		result, errMsg = "error", err.Error()
	}
	h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "back_in_stock",
		Details:      mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r)),
		Result:       result,
		Error:        errMsg,
	})
}

// List handles GET /api/v1/admin/back-in-stock.
func (h *BackInStockAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		f, err := parseBackInStockFilter(r)
		if err != nil {
			h.audit(r, adminapp.AuditBackInStockRead, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		f.Offset, f.Limit = offset, limit
		details := filterDetails(f)
		details["offset"], details["limit"] = offset, limit

		rows, err := h.grid.ListBackInStock(r.Context(), f)
		var total int
		if err == nil {
			total, err = h.grid.CountBackInStock(r.Context(), f)
		}
		if err != nil {
			h.audit(r, adminapp.AuditBackInStockRead, details, err)
			httpshared.JSONError(w, apperror.Internal("back-in-stock list failed"))
			return
		}
		out := make([]backInStockSignupJSON, 0, len(rows))
		for _, s := range rows {
			out = append(out, backInStockSignupJSON{
				ID: s.ID, ProductID: s.ProductID, ProductName: s.ProductName, ProductSlug: s.ProductSlug,
				Email: s.Email, CustomerID: s.CustomerID, CustomerName: s.CustomerName, Status: string(s.Status), ConsentText: s.ConsentText,
				CreatedAt: s.CreatedAt.UTC(), ConfirmedAt: utcPtr(s.ConfirmedAt), NotifiedAt: utcPtr(s.NotifiedAt),
				UnsubscribedAt: utcPtr(s.UnsubscribedAt),
			})
		}
		details["count"] = len(out)
		h.audit(r, adminapp.AuditBackInStockRead, details, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"signups": out, "total": total})
	}
}

type backInStockSelection struct {
	SignupIDs []string `json:"signup_ids"`
}

// decodeBackInStockSelection reads {signup_ids} (unknown fields refused).
func decodeBackInStockSelection(w http.ResponseWriter, r *http.Request) ([]string, error) {
	var req backInStockSelection
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBackInStockBatchBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return nil, apperror.Validation("invalid request body")
	}
	return req.SignupIDs, nil
}

// Export handles GET /api/v1/admin/back-in-stock/export (CSV of every
// sign-up the filters match) and POST with {signup_ids} (CSV of the
// selected sign-ups, PR-1918c2).
func (h *BackInStockAdminHandler) Export() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var f inventory.BackInStockListFilter
		var err error
		if r.Method == http.MethodPost {
			var ids []string
			if ids, err = decodeBackInStockSelection(w, r); err == nil {
				f.IDs, err = adminapp.BackInStockSelection(ids)
			}
		} else {
			f, err = parseBackInStockFilter(r)
		}
		if err != nil {
			h.audit(r, adminapp.AuditBackInStockExport, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		details := filterDetails(f)
		if f.IDs != nil {
			details["selected"] = len(f.IDs)
		}
		var buf bytes.Buffer
		count, err := h.exporter.Export(r.Context(), &buf, f)
		if err != nil {
			h.audit(r, adminapp.AuditBackInStockExport, details, err)
			httpshared.JSONError(w, apperror.Internal("back-in-stock export failed"))
			return
		}
		details["count"] = count
		h.audit(r, adminapp.AuditBackInStockExport, details, nil)
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="back-in-stock-signups.csv"`)
		_, _ = w.Write(buf.Bytes())
	}
}

// Unsubscribe handles POST /api/v1/admin/back-in-stock/unsubscribe
// (PR-1918c2): unsubscribes the listed sign-ups, all or nothing, the same
// transition as the shopper's link. Unknown sign-ups and ones that are no
// longer pending or confirmed are refused (422, error.details.rows). One
// audit entry, with ids but no addresses.
func (h *BackInStockAdminHandler) Unsubscribe() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		ids, err := decodeBackInStockSelection(w, r)
		if err == nil {
			details["count"] = len(ids)
			ids, err = h.unsub.Apply(r.Context(), ids)
		}
		if err != nil {
			var refused *inventory.BackInStockRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"signup_id": row.SignupID, "message": row.Message})
					bad = append(bad, row.SignupID)
				}
				details["refused_signup_ids"] = bad
				h.audit(r, adminapp.AuditBackInStockUnsubscribe, details, refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			h.audit(r, adminapp.AuditBackInStockUnsubscribe, details, err)
			httpshared.JSONError(w, err)
			return
		}
		details["signup_ids"] = ids
		h.audit(r, adminapp.AuditBackInStockUnsubscribe, details, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"unsubscribed": len(ids), "signup_ids": ids})
	}
}
