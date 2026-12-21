package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// PaymentAdminHandler serves the admin payment ledger and the staff settle
// actions for pending plugin payments.
type PaymentAdminHandler struct {
	payments payment.PaymentRepository
	auditor  *admin.Auditor
	grid     payment.GridReader
	staff    paymentStaffSettler
}

type paymentStaffSettler interface {
	MarkPaid(ctx context.Context, paymentID, reference string) (*payment.Payment, error)
	MarkFailed(ctx context.Context, paymentID string) (*payment.Payment, error)
}

// NewPaymentAdminHandler creates a PaymentAdminHandler.
func NewPaymentAdminHandler(payments payment.PaymentRepository, auditor *admin.Auditor) *PaymentAdminHandler {
	if payments == nil {
		panic("http: payment repository must not be nil")
	}
	if auditor == nil {
		panic("http: auditor must not be nil")
	}
	return &PaymentAdminHandler{payments: payments, auditor: auditor}
}

// WithStaffSettle enables mark-paid and mark-failed. Without it they answer 503.
func (h *PaymentAdminHandler) WithStaffSettle(staff paymentStaffSettler) *PaymentAdminHandler {
	h.staff = staff
	return h
}

type paymentResp struct {
	ID          string `json:"id"`
	OrderID     string `json:"order_id"`
	Method      string `json:"method"`
	Status      string `json:"status"`
	Amount      int64  `json:"amount"`
	Currency    string `json:"currency"`
	ProviderRef string `json:"provider_ref,omitempty"`
	// SettleByHand is true for a pending plugin payment staff may mark paid or failed.
	SettleByHand bool   `json:"settle_by_hand"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

func toPaymentResponse(p *payment.Payment) paymentResp {
	return paymentResp{
		ID:           p.ID,
		OrderID:      p.OrderID,
		Method:       string(p.Method),
		Status:       string(p.Status()),
		Amount:       p.Amount.Amount(),
		Currency:     p.Amount.Currency(),
		ProviderRef:  p.ProviderRef,
		SettleByHand: paymentsettle.SettleableByHand(p),
		CreatedAt:    p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:    p.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toPaymentResponses(list []payment.Payment) []paymentResp {
	out := make([]paymentResp, 0, len(list))
	for i := range list {
		out = append(out, toPaymentResponse(&list[i]))
	}
	return out
}

// List handles GET /api/v1/admin/payments.
func (h *PaymentAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		if orderID := strings.TrimSpace(r.URL.Query().Get("order_id")); orderID != "" {
			h.listByOrder(w, r, orderID)
			return
		}
		if h.grid != nil {
			h.listGrid(w, r, offset, limit)
			return
		}

		status := payment.PaymentStatus(strings.TrimSpace(r.URL.Query().Get("status")))
		if status != "" && !status.IsValid() {
			httpshared.JSONError(w, apperror.Validation("invalid payment status"))
			return
		}

		adminID := adminIDFromRequest(r)
		list, err := h.payments.List(r.Context(), payment.ListFilter{
			Status: status,
			Offset: offset,
			Limit:  limit,
		})
		if err != nil {
			h.auditor.LogAction(r.Context(), admin.AuditEntry{
				AdminID:      adminID,
				Action:       admin.AuditPaymentList,
				ResourceType: "payments",
				Result:       "error",
				Error:        err.Error(),
			})
			httpshared.JSONError(w, err)
			return
		}

		h.auditor.LogAction(r.Context(), admin.AuditEntry{
			AdminID:      adminID,
			Action:       admin.AuditPaymentList,
			ResourceType: "payments",
			Result:       "success",
			Details: map[string]interface{}{
				"offset": offset,
				"limit":  limit,
				"status": string(status),
				"count":  len(list),
			},
		})

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"payments": toPaymentResponses(list),
			"offset":   offset,
			"limit":    limit,
		})
	}
}

// Get handles GET /api/v1/admin/payments/{paymentId}.
func (h *PaymentAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		paymentID := r.PathValue("paymentId")
		if paymentID == "" {
			httpshared.JSONError(w, apperror.Validation("payment id is required"))
			return
		}

		adminID := adminIDFromRequest(r)
		p, err := h.payments.FindByID(r.Context(), paymentID)
		if err != nil {
			h.auditor.LogAction(r.Context(), admin.AuditEntry{
				AdminID:      adminID,
				Action:       admin.AuditPaymentRead,
				ResourceType: "payment",
				ResourceID:   paymentID,
				Result:       "error",
				Error:        err.Error(),
			})
			httpshared.JSONError(w, err)
			return
		}
		if p == nil {
			httpshared.JSONError(w, apperror.NotFound("payment not found"))
			return
		}

		h.auditor.LogAction(r.Context(), admin.AuditEntry{
			AdminID:      adminID,
			Action:       admin.AuditPaymentRead,
			ResourceType: "payment",
			ResourceID:   paymentID,
			Result:       "success",
		})

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"payment": toPaymentResponse(p),
		})
	}
}

// listByOrder answers GET /api/v1/admin/payments?order_id=… with the order's
// payment (zero or one).
func (h *PaymentAdminHandler) listByOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	p, err := h.payments.FindByOrderID(r.Context(), orderID)
	result, errText := "success", ""
	if err != nil {
		result, errText = "error", err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       admin.AuditPaymentList,
		ResourceType: "payments",
		Result:       result,
		Error:        errText,
		Details:      map[string]interface{}{"order_id": orderID},
	})
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	list := []paymentResp{}
	if p != nil {
		list = append(list, toPaymentResponse(p))
	}
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{"payments": list, "offset": 0, "limit": len(list)})
}

type markPaidRequest struct {
	Reference string `json:"reference"`
}

type markFailedRequest struct {
	Reason string `json:"reason"`
}

// MarkPaid handles POST /api/v1/admin/payments/{paymentId}/mark-paid.
func (h *PaymentAdminHandler) MarkPaid() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req markPaidRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		h.settle(w, r, admin.AuditPaymentMarkPaid, map[string]interface{}{"reference": strings.TrimSpace(req.Reference)},
			func(ctx context.Context, id string) (*payment.Payment, error) {
				return h.staff.MarkPaid(ctx, id, req.Reference)
			})
	}
}

// MarkFailed handles POST /api/v1/admin/payments/{paymentId}/mark-failed.
// The optional reason is kept in the audit log only.
func (h *PaymentAdminHandler) MarkFailed() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req markFailedRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		h.settle(w, r, admin.AuditPaymentMarkFailed, map[string]interface{}{"reason": strings.TrimSpace(req.Reason)},
			func(ctx context.Context, id string) (*payment.Payment, error) { return h.staff.MarkFailed(ctx, id) })
	}
}

func (h *PaymentAdminHandler) settle(w http.ResponseWriter, r *http.Request, action admin.AuditAction, details map[string]interface{},
	apply func(ctx context.Context, paymentID string) (*payment.Payment, error)) {
	if h.staff == nil {
		httpshared.JSONError(w, apperror.Unavailable("settling payments by hand is not available"))
		return
	}
	paymentID := r.PathValue("paymentId")
	if paymentID == "" {
		httpshared.JSONError(w, apperror.Validation("payment id is required"))
		return
	}
	p, err := apply(r.Context(), paymentID)
	entry := admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "payment",
		ResourceID:   paymentID,
		Result:       "success",
		Details:      details,
	}
	if err != nil {
		entry.Result, entry.Error = "error", err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{"payment": toPaymentResponse(p)})
}
