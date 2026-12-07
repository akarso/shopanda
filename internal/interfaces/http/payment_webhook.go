package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

const maxWebhookBodySize = 1 << 20 // 1 MB

// PaymentWebhookHandler handles incoming payment provider webhooks.
type PaymentWebhookHandler struct {
	repo     payment.PaymentRepository
	bus      *event.Bus
	verifier payment.WebhookVerifier
	settler  *orderapp.PaymentSettler
	late     *checkout.LatePayment
}

// NewPaymentWebhookHandler creates a PaymentWebhookHandler.
func NewPaymentWebhookHandler(repo payment.PaymentRepository, bus *event.Bus, verifier payment.WebhookVerifier) *PaymentWebhookHandler {
	if repo == nil {
		panic("http: payment repository must not be nil")
	}
	if bus == nil {
		panic("http: event bus must not be nil")
	}
	if verifier == nil {
		panic("http: webhook verifier must not be nil")
	}
	return &PaymentWebhookHandler{repo: repo, bus: bus, verifier: verifier}
}

// WithPaymentSettler marks the order paid when the webhook completes the
// payment (PR-1902). Nil keeps publish-only order.paid.
func (h *PaymentWebhookHandler) WithPaymentSettler(settler *orderapp.PaymentSettler) *PaymentWebhookHandler {
	if h == nil {
		return nil
	}
	h.settler = settler
	return h
}

// WithLatePayment revives a failed order when its failed payment succeeds
// late, or refunds the payment (PR-1920). Nil keeps already_processed for a
// success on a failed payment.
func (h *PaymentWebhookHandler) WithLatePayment(late *checkout.LatePayment) *PaymentWebhookHandler {
	if h == nil {
		return nil
	}
	h.late = late
	return h
}

type webhookRequest struct {
	PaymentID   string `json:"payment_id"`
	ProviderRef string `json:"provider_ref"`
	Success     bool   `json:"success"`
}

// Handle processes POST /api/v1/payments/webhook/{provider}.
func (h *PaymentWebhookHandler) Handle() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provider := r.PathValue("provider")
		if provider == "" {
			JSONError(w, apperror.Validation("provider is required"))
			return
		}

		method := payment.PaymentMethod(provider)
		// Stripe webhooks are handled only by the Stripe route, which checks
		// Stripe-Signature. If that route is not mounted, Stripe must not fall
		// through to this handler (PR-1924, F26).
		if method == payment.MethodStripe {
			JSONError(w, apperror.NotFound("not found"))
			return
		}
		// Other method codes may exist independently of this route.
		if method != payment.MethodManual {
			JSONError(w, apperror.Validation("unknown payment provider"))
			return
		}

		// Buffer the raw body for signature verification.
		// MaxBytesReader discards the remainder of oversized requests,
		// freeing the connection for keep-alive reuse.
		r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodySize)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				JSONError(w, apperror.Validation("request body too large"))
				return
			}
			JSONError(w, apperror.Validation("failed to read request body"))
			return
		}

		// Verify webhook signature.
		sig := r.Header.Get("X-Webhook-Signature")
		if verifyErr := h.verifier.Verify(provider, sig, raw); verifyErr != nil {
			if errors.Is(verifyErr, payment.ErrWebhookNotConfigured) {
				JSONError(w, apperror.Unauthorized("webhook not configured for provider"))
				return
			}
			if errors.Is(verifyErr, payment.ErrSignatureMissing) {
				JSONError(w, apperror.Unauthorized("webhook signature missing"))
				return
			}
			JSONError(w, apperror.Unauthorized("webhook signature invalid"))
			return
		}

		var req webhookRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			JSONError(w, apperror.Validation("invalid request body"))
			return
		}

		if req.PaymentID == "" {
			JSONError(w, apperror.Validation("payment_id is required"))
			return
		}

		p, err := h.repo.FindByID(r.Context(), req.PaymentID)
		if err != nil {
			JSONError(w, err)
			return
		}
		if p == nil {
			JSONError(w, apperror.NotFound("payment not found"))
			return
		}

		if p.Method != method {
			JSONError(w, apperror.Validation("provider mismatch"))
			return
		}

		// Idempotent heal: republish side-effects when money already settled
		// (mirrors payment.failed retry) so grant issuance can catch up.
		if p.Status() != payment.StatusPending {
			if !req.Success && p.Status() == payment.StatusFailed {
				if err := publishPaymentFailed(h.bus, r.Context(), "payment.webhook", p, p.Status()); err != nil {
					JSONError(w, err)
					return
				}
			}
			if req.Success && p.Status() == payment.StatusFailed && h.late != nil {
				outcome, err := h.late.ReviveFailed(r.Context(), "payment.webhook", p, req.ProviderRef)
				if err != nil {
					JSONError(w, err)
					return
				}
				JSON(w, http.StatusOK, map[string]interface{}{
					"status": string(outcome),
				})
				return
			}
			if req.Success && p.Status() == payment.StatusCompleted {
				outcome, err := settleCompletedPayment(r.Context(), h.bus, h.settler, h.late, "payment.webhook", p)
				if err != nil {
					JSONError(w, err)
					return
				}
				if refundOutcome(outcome) {
					JSON(w, http.StatusOK, map[string]interface{}{
						"status": string(outcome),
					})
					return
				}
			}
			JSON(w, http.StatusOK, map[string]interface{}{
				"status": "already_processed",
			})
			return
		}

		prevUpdatedAt := p.UpdatedAt
		oldStatus := p.Status()

		if req.Success {
			if err := p.Complete(req.ProviderRef); err != nil {
				JSONError(w, apperror.Validation(err.Error()))
				return
			}
		} else {
			if err := p.Fail(); err != nil {
				JSONError(w, apperror.Validation(err.Error()))
				return
			}
		}

		if err := h.repo.UpdateStatus(r.Context(), p, prevUpdatedAt); err != nil {
			JSONError(w, err)
			return
		}

		evtName := payment.EventPaymentCompleted
		if !req.Success {
			evtName = payment.EventPaymentFailed
		}
		if err := h.bus.Publish(r.Context(), event.New(evtName, "payment.webhook", payment.PaymentStatusChangedData{
			PaymentID:   p.ID,
			OrderID:     p.OrderID,
			OldStatus:   oldStatus,
			NewStatus:   p.Status(),
			ProviderRef: p.ProviderRef,
		})); err != nil && evtName == payment.EventPaymentFailed {
			JSONError(w, err)
			return
		}
		if req.Success {
			// Payment persist already succeeded — publish failures do not
			// HTTP 500. An order persist error does, so the provider retries
			// and already_processed settles the order again.
			outcome, err := settleCompletedPayment(r.Context(), h.bus, h.settler, h.late, "payment.webhook", p)
			if err != nil {
				JSONError(w, err)
				return
			}
			if refundOutcome(outcome) {
				JSON(w, http.StatusOK, map[string]interface{}{
					"status": string(outcome),
				})
				return
			}
		}

		JSON(w, http.StatusOK, map[string]interface{}{
			"status": "accepted",
		})
	}
}

func publishPaymentFailed(bus *event.Bus, ctx context.Context, source string, p *payment.Payment, oldStatus payment.PaymentStatus) error {
	if bus == nil || p == nil {
		return nil
	}
	return bus.Publish(ctx, event.New(payment.EventPaymentFailed, source, payment.PaymentStatusChangedData{
		PaymentID:   p.ID,
		OrderID:     p.OrderID,
		OldStatus:   oldStatus,
		NewStatus:   p.Status(),
		ProviderRef: p.ProviderRef,
	}))
}

// settleOrderAfterPayment marks the order paid and publishes order.paid
// after a completed payment persist (PR-1902). Without a settler it only
// publishes order.paid (old behaviour) and returns a nil order. Returns only
// order load/persist errors; publish errors are logged by the settler or
// ignored.
func settleOrderAfterPayment(ctx context.Context, bus *event.Bus, settler *orderapp.PaymentSettler, source string, p *payment.Payment) (*order.Order, error) {
	if p == nil {
		return nil, nil
	}
	if settler != nil {
		return settler.Settle(ctx, source, p.OrderID, p.ID)
	}
	if bus == nil {
		return nil, nil
	}
	_ = orderapp.PublishPaid(ctx, bus, source, p.OrderID, string(order.OrderStatusPending), string(order.OrderStatusPaid))
	return nil, nil
}

// settleCompletedPayment settles the order of a completed payment. When the
// order is failed (money settled after the order failed, or a late-payment
// refund that did not finish) and late is set, the payment is refunded
// (PR-1920). Returns "" when nothing was refunded.
func settleCompletedPayment(ctx context.Context, bus *event.Bus, settler *orderapp.PaymentSettler, late *checkout.LatePayment, source string, p *payment.Payment) (checkout.LatePaymentOutcome, error) {
	o, err := settleOrderAfterPayment(ctx, bus, settler, source, p)
	if err != nil {
		return "", err
	}
	if late == nil || o == nil || o.Status() != order.OrderStatusFailed {
		return "", nil
	}
	return late.RefundIfOrderFailed(ctx, source, p, o)
}

// refundOutcome reports whether the late-payment path refunded (or tried to
// refund) instead of settling.
func refundOutcome(outcome checkout.LatePaymentOutcome) bool {
	return outcome == checkout.LatePaymentRefunded || outcome == checkout.LatePaymentRefundUnavailable
}
