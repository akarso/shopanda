package admin

import (
	"bytes"
	"net/http"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// BackInStockAdminHandler lists and exports back-in-stock sign-ups for
// staff (PR-2114).
type BackInStockAdminHandler struct {
	lister   inventory.BackInStockLister
	exporter *exporter.BackInStockExporter
	auditor  *adminapp.Auditor
}

// NewBackInStockAdminHandler creates a BackInStockAdminHandler.
func NewBackInStockAdminHandler(lister inventory.BackInStockLister, auditor *adminapp.Auditor) *BackInStockAdminHandler {
	if lister == nil {
		panic("http: back-in-stock lister must not be nil")
	}
	if auditor == nil {
		panic("http: auditor must not be nil")
	}
	return &BackInStockAdminHandler{lister: lister, exporter: exporter.NewBackInStockExporter(lister), auditor: auditor}
}

type backInStockSignupJSON struct {
	ID             string     `json:"id"`
	ProductID      string     `json:"product_id"`
	ProductName    string     `json:"product_name"`
	ProductSlug    string     `json:"product_slug"`
	Email          string     `json:"email"`
	CustomerID     string     `json:"customer_id"`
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

// parseBackInStockFilter reads status, email (whole address) and product_id.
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
	f.ProductID = strings.TrimSpace(q.Get("product_id"))
	if f.ProductID != "" && !id.IsUUID(f.ProductID) {
		return f, apperror.Validation("product_id must be a product id")
	}
	return f, nil
}

// filterDetails never holds the address itself: the audit log says that
// one was searched, not whose.
func filterDetails(f inventory.BackInStockListFilter) map[string]interface{} {
	d := map[string]interface{}{"email_filter": f.Email != ""}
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
		offset, limit, err := httpshared.ParsePagination(r)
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

		rows, err := h.lister.ListBackInStock(r.Context(), f)
		if err != nil {
			h.audit(r, adminapp.AuditBackInStockRead, details, err)
			httpshared.JSONError(w, apperror.Internal("back-in-stock list failed"))
			return
		}
		out := make([]backInStockSignupJSON, 0, len(rows))
		for _, s := range rows {
			out = append(out, backInStockSignupJSON{
				ID: s.ID, ProductID: s.ProductID, ProductName: s.ProductName, ProductSlug: s.ProductSlug,
				Email: s.Email, CustomerID: s.CustomerID, Status: string(s.Status), ConsentText: s.ConsentText,
				CreatedAt: s.CreatedAt.UTC(), ConfirmedAt: utcPtr(s.ConfirmedAt), NotifiedAt: utcPtr(s.NotifiedAt),
				UnsubscribedAt: utcPtr(s.UnsubscribedAt),
			})
		}
		details["count"] = len(out)
		h.audit(r, adminapp.AuditBackInStockRead, details, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"signups": out})
	}
}

// Export handles GET /api/v1/admin/back-in-stock/export (CSV of every
// matching sign-up).
func (h *BackInStockAdminHandler) Export() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, err := parseBackInStockFilter(r)
		if err != nil {
			h.audit(r, adminapp.AuditBackInStockExport, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		details := filterDetails(f)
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
