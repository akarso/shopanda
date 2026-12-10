package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/infrastructure/stripepay"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// StripeWebhookHandler handles Stripe-specific webhook events at
// POST /api/v1/payments/webhook/stripe. It verifies the Stripe-Signature
// header and routes payment_intent events to update payment status.
type StripeWebhookHandler struct {
	repo          payment.PaymentRepository
	bus           *event.Bus
	webhookSecret string
	settler       *orderapp.PaymentSettler
	late          *checkout.LatePayment
}

// NewStripeWebhookHandler creates a StripeWebhookHandler.
func NewStripeWebhookHandler(
	repo payment.PaymentRepository,
	bus *event.Bus,
	webhookSecret string,
) *StripeWebhookHandler {
	if repo == nil {
		panic("http: payment repository must not be nil")
	}
	if bus == nil {
		panic("http: event bus must not be nil")
	}
	if webhookSecret == "" {
		panic("http: stripe webhook secret must not be empty")
	}
	return &StripeWebhookHandler{
		repo:          repo,
		bus:           bus,
		webhookSecret: webhookSecret,
	}
}

// WithPaymentSettler marks the order paid on payment_intent.succeeded
// (PR-1902). Nil keeps publish-only order.paid.
func (h *StripeWebhookHandler) WithPaymentSettler(settler *orderapp.PaymentSettler) *StripeWebhookHandler {
	if h == nil {
		return nil
	}
	h.settler = settler
	return h
}

// WithLatePayment revives a failed order when payment_intent.succeeded
// arrives for its failed payment, or refunds the payment (PR-1920). Nil
// keeps already_processed for that case.
func (h *StripeWebhookHandler) WithLatePayment(late *checkout.LatePayment) *StripeWebhookHandler {
	if h == nil {
		return nil
	}
	h.late = late
	return h
}

// stripeEvent is the subset of a Stripe event envelope we parse.
type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID             string            `json:"id"`
			PaymentIntent  string            `json:"payment_intent"`  // on Charge objects
			Amount         int64             `json:"amount"`          // original charge amount
			AmountRefunded int64             `json:"amount_refunded"` // total refunded so far
			Metadata       map[string]string `json:"metadata"`
		} `json:"object"`
	} `json:"data"`
}

// Handle returns an http.HandlerFunc for POST /api/v1/payments/webhook/stripe.
func (h *StripeWebhookHandler) Handle() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Buffer raw body for signature verification.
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

		// Verify Stripe-Signature header.
		sig := r.Header.Get("Stripe-Signature")
		if verifyErr := stripepay.VerifySignature(h.webhookSecret, sig, raw); verifyErr != nil {
			if errors.Is(verifyErr, payment.ErrSignatureMissing) {
				JSONError(w, apperror.Unauthorized("webhook signature missing"))
				return
			}
			JSONError(w, apperror.Unauthorized("webhook signature invalid"))
			return
		}

		// Parse Stripe event envelope.
		var evt stripeEvent
		if err := json.Unmarshal(raw, &evt); err != nil {
			JSONError(w, apperror.Validation("invalid request body"))
			return
		}

		if evt.ID == "" {
			JSONError(w, apperror.Validation("event id is required"))
			return
		}

		// Route by event type.
		switch evt.Type {
		case "payment_intent.succeeded", "payment_intent.payment_failed":
			h.handlePaymentIntent(w, r, evt)
		case "charge.refunded":
			h.handleChargeRefunded(w, r, evt)
		default:
			// Acknowledge unhandled event types so Stripe doesn't retry.
			JSON(w, http.StatusOK, map[string]interface{}{
				"status": "ignored",
			})
		}
	}
}

func (h *StripeWebhookHandler) handlePaymentIntent(w http.ResponseWriter, r *http.Request, evt stripeEvent) {
	paymentID := evt.Data.Object.Metadata["payment_id"]
	if paymentID == "" {
		JSONError(w, apperror.Validation("missing payment_id in event metadata"))
		return
	}

	p, err := h.repo.FindByID(r.Context(), paymentID)
	if err != nil {
		JSONError(w, err)
		return
	}
	if p == nil {
		JSONError(w, apperror.NotFound("payment not found"))
		return
	}

	if p.Method != payment.MethodStripe {
		JSONError(w, apperror.Validation("provider mismatch"))
		return
	}

	success := evt.Type == "payment_intent.succeeded"

	// Idempotency: a completed or refunded payment is already processed.
	// A failed payment still publishes payment.failed so a retry after a
	// revoke error can finish (RevokeForOrder skips missing current rows).
	// A completed payment still publishes order.paid so a retry after an
	// issuer failure can finish (IssueIdempotent is a no-op on existing rows).
	if p.Status() != payment.StatusPending {
		if !success && p.Status() == payment.StatusFailed {
			if err := paymentsettle.PublishFailed(r.Context(), h.bus, "payment.stripe_webhook", p, p.Status()); err != nil {
				JSONError(w, err)
				return
			}
		}
		// PR-1920: a retry on the same PaymentIntent succeeded after the
		// decline. Revive the failed order or refund the payment.
		if success && p.Status() == payment.StatusFailed && h.late != nil {
			outcome, err := h.late.ReviveFailed(r.Context(), "payment.stripe_webhook", p, evt.Data.Object.ID)
			if err != nil {
				JSONError(w, err)
				return
			}
			JSON(w, http.StatusOK, map[string]interface{}{
				"status": string(outcome),
			})
			return
		}
		if success && p.Status() == payment.StatusCompleted {
			outcome, err := paymentsettle.SettleCompleted(r.Context(), h.bus, h.settler, h.late, "payment.stripe_webhook", p)
			if err != nil {
				JSONError(w, err)
				return
			}
			if paymentsettle.RefundOutcome(outcome) {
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

	if success {
		if err := p.Complete(evt.Data.Object.ID); err != nil {
			JSONError(w, apperror.Internal("failed to complete payment: "+err.Error()))
			return
		}
	} else {
		if err := p.Fail(); err != nil {
			JSONError(w, apperror.Internal("failed to fail payment: "+err.Error()))
			return
		}
	}

	if err := h.repo.UpdateStatus(r.Context(), p, prevUpdatedAt); err != nil {
		JSONError(w, err)
		return
	}

	evtName := payment.EventPaymentCompleted
	if !success {
		evtName = payment.EventPaymentFailed
	}
	if err := h.bus.Publish(r.Context(), event.New(evtName, "payment.stripe_webhook", payment.PaymentStatusChangedData{
		PaymentID:   p.ID,
		OrderID:     p.OrderID,
		OldStatus:   oldStatus,
		NewStatus:   p.Status(),
		ProviderRef: p.ProviderRef,
	})); err != nil && evtName == payment.EventPaymentFailed {
		JSONError(w, err)
		return
	}
	if success {
		// Payment persist already succeeded — publish failures do not
		// HTTP 500. An order persist error does, so Stripe retries and
		// already_processed settles the order again.
		outcome, err := paymentsettle.SettleCompleted(r.Context(), h.bus, h.settler, h.late, "payment.stripe_webhook", p)
		if err != nil {
			JSONError(w, err)
			return
		}
		if paymentsettle.RefundOutcome(outcome) {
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

func (h *StripeWebhookHandler) handleChargeRefunded(w http.ResponseWriter, r *http.Request, evt stripeEvent) {
	paymentID := evt.Data.Object.Metadata["payment_id"]
	if paymentID == "" {
		JSONError(w, apperror.Validation("missing payment_id in charge metadata"))
		return
	}

	p, err := h.repo.FindByID(r.Context(), paymentID)
	if err != nil {
		JSONError(w, err)
		return
	}
	if p == nil {
		JSONError(w, apperror.NotFound("payment not found"))
		return
	}

	if p.Method != payment.MethodStripe {
		JSONError(w, apperror.Validation("provider mismatch"))
		return
	}

	// Verify the charge's PaymentIntent matches our stored ProviderRef.
	if evt.Data.Object.PaymentIntent == "" || evt.Data.Object.PaymentIntent != p.ProviderRef {
		JSONError(w, apperror.Validation("payment_intent mismatch"))
		return
	}

	// Idempotency: already refunded.
	if p.Status() == payment.StatusRefunded {
		JSON(w, http.StatusOK, map[string]interface{}{
			"status": "already_processed",
		})
		return
	}

	// Only transition to refunded on full refund. Partial refunds are
	// acknowledged but do not change payment status (the domain model does
	// not yet support a partially_refunded state).
	if evt.Data.Object.Amount > 0 && evt.Data.Object.AmountRefunded < evt.Data.Object.Amount {
		JSON(w, http.StatusOK, map[string]interface{}{
			"status": "partial_refund_acknowledged",
		})
		return
	}

	prevUpdatedAt := p.UpdatedAt
	oldStatus := p.Status()

	if err := p.Refund(); err != nil {
		JSONError(w, apperror.Validation(err.Error()))
		return
	}

	if err := h.repo.UpdateStatus(r.Context(), p, prevUpdatedAt); err != nil {
		JSONError(w, err)
		return
	}

	_ = h.bus.Publish(r.Context(), event.New(payment.EventPaymentRefunded, "payment.stripe_webhook", payment.PaymentStatusChangedData{
		PaymentID:   p.ID,
		OrderID:     p.OrderID,
		OldStatus:   oldStatus,
		NewStatus:   p.Status(),
		ProviderRef: p.ProviderRef,
	}))

	JSON(w, http.StatusOK, map[string]interface{}{
		"status": "accepted",
	})
}
