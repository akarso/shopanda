package admin

import (
	"context"
	"encoding/json"
	"net/http"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// RefundHandler handles POST /api/v1/admin/orders/{orderId}/refund.
type RefundHandler struct {
	payments payment.PaymentRepository
	refunder func(payment.PaymentMethod) (payment.Refunder, bool)
	bus      *event.Bus
	credit   fullRefundCredit
}

// fullRefundCredit gives back the store credit used on the order when its
// payment is refunded in full (PR-2104).
type fullRefundCredit interface {
	FullRefundCredit(ctx context.Context, orderID string) (returnsApp.FullRefundCredit, error)
	RestoreFullRefundCredit(ctx context.Context, c returnsApp.FullRefundCredit, paymentID string) error
}

// WithStoreCredit makes the full refund give the order's store credit back.
// Without it the refund covers the card payment only.
func (h *RefundHandler) WithStoreCredit(credit fullRefundCredit) *RefundHandler {
	h.credit = credit
	return h
}

// NewRefundHandler creates a RefundHandler.
func NewRefundHandler(payments payment.PaymentRepository, refunder func(payment.PaymentMethod) (payment.Refunder, bool), bus *event.Bus) *RefundHandler {
	if payments == nil {
		panic("http: payment repository must not be nil")
	}
	if refunder == nil {
		panic("http: refunder must not be nil")
	}
	if bus == nil {
		panic("http: event bus must not be nil")
	}
	return &RefundHandler{payments: payments, refunder: refunder, bus: bus}
}

type refundRequest struct {
	Amount int64 `json:"amount"`
}

// Refund handles POST /api/v1/admin/orders/{orderId}/refund.
func (h *RefundHandler) Refund() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		orderID := r.PathValue("orderId")
		if orderID == "" {
			httpshared.JSONError(w, apperror.Validation("order id is required"))
			return
		}

		var req refundRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}

		if req.Amount <= 0 {
			httpshared.JSONError(w, apperror.Validation("amount must be positive"))
			return
		}

		p, err := h.payments.FindByOrderID(r.Context(), orderID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if p == nil {
			httpshared.JSONError(w, apperror.NotFound("payment not found for order"))
			return
		}

		if p.ProviderRef == "" {
			httpshared.JSONError(w, apperror.Validation("payment has no provider reference"))
			return
		}

		if req.Amount != p.Amount.Amount() {
			httpshared.JSONError(w, apperror.Validation("only full refunds are supported; amount must equal payment amount"))
			return
		}

		if p.Status() != payment.StatusCompleted {
			httpshared.JSONError(w, apperror.Validation("payment is not in a refundable state"))
			return
		}

		refunder, ok := h.refunder(p.Method)
		if !ok || refunder == nil {
			httpshared.JSONError(w, apperror.Validation("payment method does not support provider refunds"))
			return
		}

		// The store credit owed is checked before any money moves.
		var credit returnsApp.FullRefundCredit
		if h.credit != nil {
			credit, err = h.credit.FullRefundCredit(r.Context(), p.OrderID)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
		}

		// Call the provider to create the refund. The reference full:<payment
		// id> names the full refund of this payment, so a retry keeps the key.
		result, err := refunder.Refund(r.Context(), p.ProviderRef, req.Amount, p.Currency(), "full:"+p.ID)
		if err != nil {
			httpshared.JSONError(w, apperror.Internal("refund failed: "+err.Error()))
			return
		}

		// Store credit goes back before the payment is marked refunded: after
		// a failure the payment is still completed, and a retry replays the
		// provider refund and credits once (key full-refund:<payment id>).
		if h.credit != nil {
			if err := h.credit.RestoreFullRefundCredit(r.Context(), credit, p.ID); err != nil {
				httpshared.JSONError(w, apperror.Internal("card refunded, store credit not given back; retry the refund"))
				return
			}
		}

		// Transition payment status.
		prevUpdatedAt := p.UpdatedAt
		oldStatus := p.Status()

		if err := p.Refund(); err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		if err := h.payments.UpdateStatus(r.Context(), p, prevUpdatedAt); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		_ = h.bus.Publish(r.Context(), event.New(payment.EventPaymentRefunded, "payment.admin_refund", payment.PaymentStatusChangedData{
			PaymentID:   p.ID,
			OrderID:     p.OrderID,
			OldStatus:   oldStatus,
			NewStatus:   p.Status(),
			ProviderRef: result.ProviderRef,
		}))

		var creditAmount int64
		if credit.Amount.Currency() != "" {
			creditAmount = credit.Amount.Amount()
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"refund": map[string]interface{}{
				"payment_id":          p.ID,
				"order_id":            p.OrderID,
				"provider_ref":        result.ProviderRef,
				"status":              string(p.Status()),
				"store_credit_amount": creditAmount,
			},
		})
	}
}
