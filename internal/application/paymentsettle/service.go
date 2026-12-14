// Package paymentsettle applies a provider's verdict (paid or failed) to a
// payment and its order. It is shared by the payment webhooks and the plugin
// payments port, so every route settles money the same way.
package paymentsettle

import (
	"context"
	"errors"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// Outcome names the result of Apply. Besides the two values below it can be any
// checkout.LatePaymentOutcome (revived, refunded, refund_unavailable, ...).
type Outcome string

const (
	// OutcomeAccepted: the payment was pending and now carries the verdict.
	OutcomeAccepted Outcome = "accepted"
	// OutcomeAlreadyProcessed: the payment was already final; side effects were
	// re-applied where they are idempotent.
	OutcomeAlreadyProcessed Outcome = "already_processed"
)

// Service settles payments.
type Service struct {
	repo    payment.PaymentRepository
	bus     *event.Bus
	settler *orderapp.PaymentSettler
	late    *checkout.LatePayment
}

// New creates a Service. Both arguments are required.
func New(repo payment.PaymentRepository, bus *event.Bus) *Service {
	if repo == nil || bus == nil {
		panic("paymentsettle: repository and event bus must not be nil")
	}
	return &Service{repo: repo, bus: bus}
}

// WithPaymentSettler marks the order paid when a payment completes. Nil keeps
// publish-only order.paid.
func (s *Service) WithPaymentSettler(settler *orderapp.PaymentSettler) *Service {
	s.settler = settler
	return s
}

// WithLatePayment revives a failed order when its failed payment succeeds late,
// or refunds the payment. Nil keeps already_processed for that case.
func (s *Service) WithLatePayment(late *checkout.LatePayment) *Service {
	s.late = late
	return s
}

// Find loads a payment by id; it returns apperror.NotFound when missing.
func (s *Service) Find(ctx context.Context, id string) (*payment.Payment, error) {
	p, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, apperror.NotFound("payment not found")
	}
	return p, nil
}

// Result is Apply's outcome plus facts the webhooks do not report.
type Result struct {
	Outcome Outcome
	// OrderNotPayable is true when the money settled but the order cannot take it:
	// it is cancelled, or failed without a late-payment service to refund. The money
	// is held; someone must refund it. Webhook answers are unchanged by this.
	OrderNotPayable bool
}

// Apply records the provider's verdict for p. source labels the events.
// A returned error means nothing final happened for the part that failed (a
// provider webhook answers 500 and retries); repeating the call is safe.
func (s *Service) Apply(ctx context.Context, source string, p *payment.Payment, success bool, providerRef string) (Outcome, error) {
	out, _, err := s.apply(ctx, source, p, success, providerRef, false)
	return out, err
}

// ApplyResult is Apply with the extra facts of Result.
//
// The extra facts need an order settler: without one every check would silently turn
// off, so ApplyResult fails closed. Webhooks must not depend on Result: Apply ignores it.
func (s *Service) ApplyResult(ctx context.Context, source string, p *payment.Payment, success bool, providerRef string) (Result, error) {
	if s.settler == nil {
		return Result{}, errors.New("paymentsettle: ApplyResult needs an order settler")
	}
	out, notPayable, err := s.apply(ctx, source, p, success, providerRef, true)
	return Result{Outcome: out, OrderNotPayable: notPayable}, err
}

// apply does the work; detail asks for the unplaced-money judgement (extra reads only
// the plugin port wants, never the webhooks).
func (s *Service) apply(ctx context.Context, source string, p *payment.Payment, success bool, providerRef string, detail bool) (Outcome, bool, error) {
	// Idempotent heal: republish side-effects when money already settled
	// (mirrors payment.failed retry) so grant issuance can catch up.
	notPayable := false
	if p.Status() != payment.StatusPending {
		if !success && p.Status() == payment.StatusFailed {
			if err := PublishFailed(ctx, s.bus, source, p, p.Status()); err != nil {
				return "", false, err
			}
		}
		if success && p.Status() == payment.StatusFailed && s.late != nil {
			outcome, res, err := s.late.ReviveFailedSettled(ctx, source, p, providerRef)
			if err != nil {
				return "", false, err
			}
			// Completed without a revive: the order was not failed, but it may still be
			// unable to take the money (cancelled or paid by another payment).
			if res == nil {
				return Outcome(outcome), false, nil
			}
			return Outcome(outcome), s.unplaced(detail, *res, true), nil
		}
		if success && p.Status() == payment.StatusCompleted {
			outcome, res, err := settleCompleted(ctx, s.bus, s.settler, s.late, source, p)
			if err != nil {
				return "", false, err
			}
			if RefundOutcome(outcome) {
				return Outcome(outcome), false, nil
			}
			notPayable = s.unplaced(detail, res, false)
		}
		return OutcomeAlreadyProcessed, notPayable, nil
	}

	prevUpdatedAt := p.UpdatedAt
	oldStatus := p.Status()

	if success {
		if err := p.Complete(providerRef); err != nil {
			return "", false, apperror.Validation(err.Error())
		}
	} else {
		if err := p.Fail(); err != nil {
			return "", false, apperror.Validation(err.Error())
		}
	}

	if err := s.repo.UpdateStatus(ctx, p, prevUpdatedAt); err != nil {
		return "", false, err
	}

	evtName := payment.EventPaymentCompleted
	if !success {
		evtName = payment.EventPaymentFailed
	}
	if err := s.bus.Publish(ctx, event.New(evtName, source, payment.PaymentStatusChangedData{
		PaymentID:   p.ID,
		OrderID:     p.OrderID,
		OldStatus:   oldStatus,
		NewStatus:   p.Status(),
		ProviderRef: p.ProviderRef,
	})); err != nil && evtName == payment.EventPaymentFailed {
		return "", false, err
	}
	if success {
		// Payment persist already succeeded: publish failures do not fail the
		// call. An order persist error does, so the caller retries and
		// already_processed settles the order again.
		outcome, res, err := settleCompleted(ctx, s.bus, s.settler, s.late, source, p)
		if err != nil {
			return "", false, err
		}
		if RefundOutcome(outcome) {
			return Outcome(outcome), false, nil
		}
		notPayable = s.unplaced(detail, res, true)
	}
	return OutcomeAccepted, notPayable, nil
}

// PublishFailed publishes payment.failed for p.
func PublishFailed(ctx context.Context, bus *event.Bus, source string, p *payment.Payment, oldStatus payment.PaymentStatus) error {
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

// settleOrderAfterPayment marks the order paid and publishes order.paid after a
// completed payment persist (PR-1902). Without a settler it only publishes
// order.paid (old behaviour) and returns a nil order. Returns only order
// load/persist errors; publish errors are logged by the settler or ignored.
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

// SettleCompleted settles the order of a completed payment. When the order is
// failed (money settled after the order failed, or a late-payment refund that
// did not finish) and late is set, the payment is refunded (PR-1920). Returns
// "" when nothing was refunded.
func SettleCompleted(ctx context.Context, bus *event.Bus, settler *orderapp.PaymentSettler, late *checkout.LatePayment, source string, p *payment.Payment) (checkout.LatePaymentOutcome, error) {
	outcome, _, err := settleCompleted(ctx, bus, settler, late, source, p)
	return outcome, err
}

// settleCompleted is SettleCompleted that also returns the settle result.
func settleCompleted(ctx context.Context, bus *event.Bus, settler *orderapp.PaymentSettler, late *checkout.LatePayment, source string, p *payment.Payment) (checkout.LatePaymentOutcome, orderapp.SettleResult, error) {
	var res orderapp.SettleResult
	switch {
	case p == nil:
		return "", res, nil
	case settler != nil:
		var err error
		if res, err = settler.SettleDetailed(ctx, source, p.OrderID, p.ID); err != nil {
			return "", res, err
		}
	default:
		_, err := settleOrderAfterPayment(ctx, bus, nil, source, p)
		return "", res, err
	}
	if late == nil || res.Order == nil || res.Order.Status() != order.OrderStatusFailed {
		return "", res, nil
	}
	outcome, err := late.RefundIfOrderFailed(ctx, source, p, res.Order)
	return outcome, res, err
}

// unplaced reports money that settled but did not pay the order. Like Settle, only
// pending and confirmed orders take money. A missing order is unplaced too. An order
// already paid is unplaced for a first completion (it was paid some other way) and
// fine for a repeat of a payment that completed earlier (an order has one payment, so
// it was this payment that paid it). Webhooks never ask (detail false).
func (s *Service) unplaced(detail bool, res orderapp.SettleResult, firstCompletion bool) bool {
	if !detail {
		return false
	}
	if res.Order == nil {
		return true
	}
	switch res.Previous {
	case order.OrderStatusPending, order.OrderStatusConfirmed:
		return false
	case order.OrderStatusPaid:
		return firstCompletion
	default:
		return true
	}
}

// RefundOutcome reports whether the late-payment path refunded (or tried to
// refund) instead of settling.
func RefundOutcome(outcome checkout.LatePaymentOutcome) bool {
	return outcome == checkout.LatePaymentRefunded || outcome == checkout.LatePaymentRefundUnavailable
}
