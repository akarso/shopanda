package checkout

import (
	"context"
	"errors"
	"fmt"
	"strings"

	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// LatePaymentOutcome is what LatePayment did with a provider success.
type LatePaymentOutcome string

const (
	// LatePaymentRevived: the failed order took its stock and store credit
	// back and is paid.
	LatePaymentRevived LatePaymentOutcome = "revived"
	// LatePaymentRefunded: the order stays failed; the payment was refunded.
	LatePaymentRefunded LatePaymentOutcome = "refunded"
	// LatePaymentRefundUnavailable: the order stays failed; the provider
	// has no refund API (or the payment no provider reference). Logged.
	LatePaymentRefundUnavailable LatePaymentOutcome = "refund_unavailable"
	// LatePaymentCompleted: the payment was failed but its order was not;
	// the payment is completed and the order settled as usual.
	LatePaymentCompleted LatePaymentOutcome = "completed"
	// LatePaymentAlreadyProcessed: another call resolved it, or nothing to do.
	LatePaymentAlreadyProcessed LatePaymentOutcome = "already_processed"
)

const latePaymentRetakeKeyPrefix = "checkout:late-payment:"

func latePaymentRetakeKey(paymentID string) string {
	return latePaymentRetakeKeyPrefix + paymentID
}

func latePaymentRetakeNote(orderID string) string {
	return "checkout: take store credit again for late payment (" + orderID + ")"
}

// RefunderLookup returns the refund API for a payment method
// (payment.ProviderRegistry.Refunder).
type RefunderLookup func(method payment.PaymentMethod) (payment.Refunder, bool)

type latePaymentOrderReader interface {
	FindByID(ctx context.Context, id string) (*order.Order, error)
}

// LatePayment handles a provider success that arrives after the payment
// failed (decision D8, PR-1920): the failed order is revived when it can
// take back its stock and store credit, otherwise the payment is refunded
// and the order stays failed. A completed payment whose order is failed
// (a refund that did not finish, or money settled after the order failed)
// is refunded too.
//
// Guards: the revive needs the payment still failed (checked in its
// transaction). The refund first moves the payment failed → completed
// (optimistic lock), so a concurrent revive stops, and refunds only while
// the order is failed. A completed payment cannot fail again, so a revived
// order is never refunded and a refunded one never revived.
type LatePayment struct {
	payments  payment.PaymentRepository
	orders    latePaymentOrderReader
	reviver   order.LatePaymentReviver
	settler   *orderapp.PaymentSettler
	refunders RefunderLookup
	bus       *event.Bus
	log       logger.Logger
}

// NewLatePayment returns a LatePayment. bus may be nil (no events);
// refunders may be nil (no refunds: logged as refund_unavailable).
func NewLatePayment(
	payments payment.PaymentRepository,
	orders latePaymentOrderReader,
	reviver order.LatePaymentReviver,
	settler *orderapp.PaymentSettler,
	refunders RefunderLookup,
	bus *event.Bus,
	log logger.Logger,
) *LatePayment {
	if payments == nil {
		panic("checkout: late payment: payments must not be nil")
	}
	if orders == nil {
		panic("checkout: late payment: orders must not be nil")
	}
	if reviver == nil {
		panic("checkout: late payment: reviver must not be nil")
	}
	if settler == nil {
		panic("checkout: late payment: settler must not be nil")
	}
	if log == nil {
		panic("checkout: late payment: logger must not be nil")
	}
	return &LatePayment{
		payments:  payments,
		orders:    orders,
		reviver:   reviver,
		settler:   settler,
		refunders: refunders,
		bus:       bus,
		log:       log,
	}
}

// ReviveFailed handles a provider success for a failed payment. A returned
// error means nothing final happened (load/persist/provider error); the
// webhook answers 500 so the provider retries.
func (l *LatePayment) ReviveFailed(ctx context.Context, source string, p *payment.Payment, providerRef string) (LatePaymentOutcome, error) {
	outcome, _, err := l.ReviveFailedSettled(ctx, source, p, providerRef)
	return outcome, err
}

// ReviveFailedSettled is ReviveFailed that also returns the settle result when the
// payment was completed without a revive (nil otherwise), so the caller can tell an
// order that could not take the money from a paid one without reading it again.
// Webhook behaviour must not depend on the extra result.
func (l *LatePayment) ReviveFailedSettled(ctx context.Context, source string, p *payment.Payment, providerRef string) (LatePaymentOutcome, *orderapp.SettleResult, error) {
	if p == nil || p.Status() != payment.StatusFailed {
		return LatePaymentAlreadyProcessed, nil, nil
	}
	o, err := l.orders.FindByID(ctx, p.OrderID)
	if err != nil {
		return "", nil, fmt.Errorf("checkout: late payment: load order: %w", err)
	}
	if o == nil {
		l.log.Error("checkout.late_payment.order_missing", nil, l.fields(source, p.OrderID, p.ID))
		return LatePaymentAlreadyProcessed, nil, nil
	}
	if o.Status() != order.OrderStatusFailed {
		return l.completeWithoutRevive(ctx, source, p, providerRef)
	}

	completed := *p
	if err := completed.CompleteAfterFailure(providerRef); err != nil {
		return "", nil, fmt.Errorf("checkout: late payment: %w", err)
	}
	reopened := *o
	if err := reopened.ReopenForLatePayment(); err != nil {
		return "", nil, fmt.Errorf("checkout: late payment: %w", err)
	}
	result, err := l.reviver.ReviveForLatePayment(ctx, order.LatePaymentRevival{
		Order:              &reopened,
		PaymentID:          completed.ID,
		PaymentStatus:      string(completed.Status()),
		PaymentProviderRef: completed.ProviderRef,
		PaymentUpdatedAt:   completed.UpdatedAt,
		StoreCredit:        o.StoreCreditApplied,
		CreditRestore: order.StoreCreditLedgerKey{
			Key:  paymentFailedCreditKey(o.ID),
			Note: paymentFailedCreditNote(o.ID),
		},
		CreditRetake: order.StoreCreditLedgerKey{
			Key:  latePaymentRetakeKey(p.ID),
			Note: latePaymentRetakeNote(o.ID),
		},
	})
	var refused *order.ReviveRefusedError
	switch {
	case err == nil:
	case errors.Is(err, order.ErrLatePaymentResolved):
		return LatePaymentAlreadyProcessed, nil, nil
	case errors.As(err, &refused):
		out, err := l.refund(ctx, source, p, refused.Error())
		return out, nil, err
	default:
		return "", nil, fmt.Errorf("checkout: late payment: revive: %w", err)
	}

	fields := l.fields(source, o.ID, p.ID)
	fields["reserved"] = result.Reserved
	if result.CouponCode != "" {
		fields["coupon_code"] = result.CouponCode
	}
	if result.CouponExhausted {
		l.log.Warn("checkout.late_payment.coupon_exhausted", fields)
	}
	l.log.Info("checkout.late_payment.revived", fields)
	l.publishPayment(ctx, payment.EventPaymentCompleted, source, &completed, payment.StatusFailed, completed.ProviderRef)
	// pending → paid and order.paid. An error answers 500; the retry finds
	// the payment completed and the webhook settles the order again.
	if _, err := l.settler.Settle(ctx, source, o.ID, p.ID); err != nil {
		return "", nil, err
	}
	return LatePaymentRevived, nil, nil
}

// RefundIfOrderFailed refunds a completed payment whose order is failed
// (o is the order the settler just read). Any other order is left as is.
func (l *LatePayment) RefundIfOrderFailed(ctx context.Context, source string, p *payment.Payment, o *order.Order) (LatePaymentOutcome, error) {
	if p == nil || o == nil || o.Status() != order.OrderStatusFailed || p.Status() != payment.StatusCompleted {
		return LatePaymentAlreadyProcessed, nil
	}
	return l.refund(ctx, source, p, "order_failed")
}

// completeWithoutRevive completes a failed payment whose order is not
// failed (the failed-payment compensation did not fail it) and settles the
// order as a normal success.
func (l *LatePayment) completeWithoutRevive(ctx context.Context, source string, p *payment.Payment, providerRef string) (LatePaymentOutcome, *orderapp.SettleResult, error) {
	completed := *p
	if err := completed.CompleteAfterFailure(providerRef); err != nil {
		return "", nil, fmt.Errorf("checkout: late payment: %w", err)
	}
	if err := l.payments.UpdateStatus(ctx, &completed, p.UpdatedAt); err != nil {
		if apperror.Is(err, apperror.CodeConflict) {
			return LatePaymentAlreadyProcessed, nil, nil
		}
		return "", nil, fmt.Errorf("checkout: late payment: complete payment: %w", err)
	}
	l.publishPayment(ctx, payment.EventPaymentCompleted, source, &completed, payment.StatusFailed, completed.ProviderRef)
	res, err := l.settler.SettleDetailed(ctx, source, completed.OrderID, completed.ID)
	if err != nil {
		return "", nil, err
	}
	if res.Order != nil && res.Order.Status() == order.OrderStatusFailed {
		// Failed between the read and the settle.
		out, err := l.refund(ctx, source, &completed, "order_failed")
		return out, nil, err
	}
	return LatePaymentCompleted, &res, nil
}

// refund claims the payment for a refund (failed → completed), refunds the
// full amount through the provider and marks the payment refunded. The
// order stays failed.
func (l *LatePayment) refund(ctx context.Context, source string, p *payment.Payment, reason string) (LatePaymentOutcome, error) {
	fields := l.fields(source, p.OrderID, p.ID)
	fields["reason"] = reason

	// Work from the stored row: its updated_at is the optimistic lock.
	cur, err := l.payments.FindByID(ctx, p.ID)
	if err != nil {
		return "", fmt.Errorf("checkout: late payment: load payment: %w", err)
	}
	if cur == nil {
		return LatePaymentAlreadyProcessed, nil
	}
	if cur.Status() == payment.StatusFailed {
		claimed := *cur
		if err := claimed.CompleteAfterFailure(""); err != nil {
			return "", fmt.Errorf("checkout: late payment: %w", err)
		}
		err := l.payments.UpdateStatus(ctx, &claimed, cur.UpdatedAt)
		if err != nil && !apperror.Is(err, apperror.CodeConflict) {
			return "", fmt.Errorf("checkout: late payment: claim payment for refund: %w", err)
		}
		// Reload either way: the stored updated_at (optimistic lock) is
		// what the next write compares, and a conflict means another call
		// moved the payment on.
		reloaded, ferr := l.payments.FindByID(ctx, cur.ID)
		if ferr != nil {
			return "", fmt.Errorf("checkout: late payment: reload payment: %w", ferr)
		}
		if reloaded == nil || reloaded.Status() == payment.StatusFailed {
			return "", fmt.Errorf("checkout: late payment: payment %s changed concurrently", cur.ID)
		}
		cur = reloaded
	}
	if cur.Status() != payment.StatusCompleted {
		return LatePaymentAlreadyProcessed, nil
	}
	// Once the payment is completed nothing can reopen the order (a revive
	// needs the payment failed), so a failed order here stays failed.
	o, err := l.orders.FindByID(ctx, cur.OrderID)
	if err != nil {
		return "", fmt.Errorf("checkout: late payment: load order: %w", err)
	}
	if o == nil || o.Status() != order.OrderStatusFailed {
		return LatePaymentAlreadyProcessed, nil
	}

	var refunder payment.Refunder
	if l.refunders != nil {
		refunder, _ = l.refunders(cur.Method)
	}
	if refunder == nil || strings.TrimSpace(cur.ProviderRef) == "" {
		l.log.Error("checkout.late_payment.refund_unavailable", nil, fields)
		return LatePaymentRefundUnavailable, nil
	}
	refund, err := refunder.Refund(ctx, cur.ProviderRef, cur.Amount.Amount(), cur.Currency(), "revive-refund:"+cur.ID)
	if err != nil {
		l.log.Error("checkout.late_payment.refund_failed", err, fields)
		return "", fmt.Errorf("checkout: late payment: refund: %w", err)
	}

	refunded := *cur
	if err := refunded.Refund(); err != nil {
		return "", fmt.Errorf("checkout: late payment: %w", err)
	}
	if err := l.payments.UpdateStatus(ctx, &refunded, cur.UpdatedAt); err != nil {
		if !apperror.Is(err, apperror.CodeConflict) {
			return "", fmt.Errorf("checkout: late payment: mark refunded: %w", err)
		}
		reloaded, ferr := l.payments.FindByID(ctx, cur.ID)
		if ferr != nil || reloaded == nil || reloaded.Status() != payment.StatusRefunded {
			return "", fmt.Errorf("checkout: late payment: mark refunded: %w", err)
		}
		// charge.refunded (or a concurrent call) marked it first.
	} else {
		l.publishPayment(ctx, payment.EventPaymentRefunded, source, &refunded, payment.StatusCompleted, refund.ProviderRef)
	}
	fields["refund_ref"] = refund.ProviderRef
	l.log.Error("checkout.late_payment.refunded", nil, fields)
	return LatePaymentRefunded, nil
}

func (l *LatePayment) publishPayment(ctx context.Context, name, source string, p *payment.Payment, old payment.PaymentStatus, providerRef string) {
	if l.bus == nil {
		return
	}
	if err := l.bus.Publish(ctx, event.New(name, source, payment.PaymentStatusChangedData{
		PaymentID:   p.ID,
		OrderID:     p.OrderID,
		OldStatus:   old,
		NewStatus:   p.Status(),
		ProviderRef: providerRef,
	})); err != nil {
		fields := l.fields(source, p.OrderID, p.ID)
		fields["event"] = name
		l.log.Error("checkout.late_payment.publish_failed", err, fields)
	}
}

func (l *LatePayment) fields(source, orderID, paymentID string) map[string]interface{} {
	return map[string]interface{}{
		"order_id":   orderID,
		"payment_id": paymentID,
		"source":     source,
	}
}
