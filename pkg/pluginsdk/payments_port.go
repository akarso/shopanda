package pluginsdk

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/pkg/extapi"
)

// Typed MarkPaid errors. Both are conflicts (IsConflict). Do not confirm to the
// provider when you get one, and alert on ErrPaymentNeedsRefund: the money is held.
var (
	// ErrPaymentRefunded: a late payment arrived after the order failed and could not
	// be revived; the core refunded it.
	ErrPaymentRefunded = apperror.Conflict("late payment was refunded: the order could not be revived")
	// ErrPaymentNeedsRefund: the money is held and the core did NOT refund it; the
	// operator must, at the provider. Returned when the provider has no refund API (or
	// no ref), and when the payment completed but its order cannot take the money
	// (cancelled, failed, or already paid some other way). The core never
	// attempts a refund for those last cases.
	ErrPaymentNeedsRefund = apperror.Conflict("late payment needs a manual refund: the order could not be revived and no automatic refund is possible")
)

// PaymentsPort settles payments of the payment methods the calling plugin
// registered with RegisterPaymentMethod (async confirmation, e.g. from a
// provider webhook route). A payment of another plugin's method, or an unknown id,
// is reported as NotFound (the port does not reveal which ids exist).
//
// Rules:
//   - MarkPaid takes what the provider says was paid (amountMinor, currency); a
//     difference from the payment is refused (IsValidation) and nothing is settled.
//   - MarkPaid returns nil only when the payment ends up paid (completed, or a late
//     payment that revived its order). It returns ErrPaymentRefunded,
//     ErrPaymentNeedsRefund, or a conflict when the payment is failed and cannot be
//     revived: do not tell the provider "ok" then.
//   - MarkPaid on a pending payment completes it and settles its order. Repeating it
//     with the same providerRef is safe, also after a concurrent-update conflict (the
//     port reloads and repeats the settlement); a different providerRef is a conflict.
//   - MarkPaid on a failed payment is a late payment: the core revives the order or
//     refunds the payment, like a late Stripe webhook.
//   - MarkFailed on a pending payment fails it (reason is logged). On a failed
//     payment it does nothing (no repeated events). On a completed or refunded one it
//     is a conflict.
//
// The plugin must verify the provider's own signature before calling: the port
// trusts its caller.
type PaymentsPort interface {
	MarkPaid(ctx context.Context, paymentID, providerRef string, amountMinor int64, currency string) error
	MarkFailed(ctx context.Context, paymentID, reason string) error
	Get(ctx context.Context, paymentID string) (*extapi.PaymentView, error)
}

// OutcomeOrderNotPayable is the backend outcome for settled money on a cancelled or
// failed order that was not refunded.
const OutcomeOrderNotPayable = "order_not_payable"

// PaymentsBackend is what the composition root binds for CapPayments (see
// NewPaymentsBackend). It is not plugin-facing.
type PaymentsBackend interface {
	FindPayment(ctx context.Context, id string) (*payment.Payment, error)
	// ApplyPayment records the verdict; detail is the provider ref on success and
	// the failure reason otherwise (logged).
	ApplyPayment(ctx context.Context, source string, p *payment.Payment, success bool, detail string) (string, error)
}

type paymentsBackend struct {
	svc *paymentsettle.Service
	log logger.Logger
}

// NewPaymentsBackend adapts the core settle service for BindPaymentsPort.
func NewPaymentsBackend(svc *paymentsettle.Service, log logger.Logger) PaymentsBackend {
	if svc == nil || log == nil {
		panic("pluginsdk: NewPaymentsBackend: service and logger are required")
	}
	return &paymentsBackend{svc: svc, log: log}
}

func (b *paymentsBackend) FindPayment(ctx context.Context, id string) (*payment.Payment, error) {
	return b.svc.Find(ctx, id)
}

func (b *paymentsBackend) ApplyPayment(ctx context.Context, source string, p *payment.Payment, success bool, detail string) (string, error) {
	ref := ""
	if success {
		ref = detail
	} else {
		logger.WithContext(b.log, ctx).Info("plugin_payment.marked_failed", map[string]interface{}{"payment_id": p.ID, "source": source, "reason": truncateText(detail, 200)})
	}
	wasCompleted := p.Status() == payment.StatusCompleted
	res, err := b.svc.ApplyResult(ctx, source, p, success, ref)
	out := res.Outcome
	if err == nil && res.OrderNotPayable {
		// The customer paid but the order cannot take it: held money, alertable.
		// Error once, on the first completion; provider retries of the 409 only warn.
		fields := map[string]interface{}{"payment_id": p.ID, "order_id": p.OrderID}
		if wasCompleted {
			logger.WithContext(b.log, ctx).Warn("plugin_payment.order_not_payable_repeat", fields)
		} else {
			logger.WithContext(b.log, ctx).Error("plugin_payment.order_not_payable", ErrPaymentNeedsRefund, fields)
		}
		return OutcomeOrderNotPayable, nil
	}
	if err == nil && out != paymentsettle.OutcomeAccepted && out != paymentsettle.OutcomeAlreadyProcessed {
		fields := map[string]interface{}{"payment_id": p.ID, "order_id": p.OrderID, "outcome": string(out)}
		if checkout.LatePaymentOutcome(out) == checkout.LatePaymentRefundUnavailable {
			// Money is held and needs a manual refund: alertable.
			logger.WithContext(b.log, ctx).Error("plugin_payment.needs_manual_refund", ErrPaymentNeedsRefund, fields)
		} else {
			logger.WithContext(b.log, ctx).Info("plugin_payment.settle_outcome", fields)
		}
	}
	return string(out), err
}

type paymentsPort struct {
	backend PaymentsBackend
	plugin  string
	owner   func(method string) (string, bool)
}

func newPaymentsPort(b PaymentsBackend, pluginName string, owner func(string) (string, bool)) PaymentsPort {
	return &paymentsPort{backend: b, plugin: pluginName, owner: owner}
}

func (p *paymentsPort) source() string { return "plugin.payment:" + p.plugin }

// load finds the payment and refuses one whose method this plugin did not register.
func (p *paymentsPort) load(ctx context.Context, id string) (*payment.Payment, error) {
	if id == "" {
		return nil, apperror.Validation("payment id is required")
	}
	pay, err := p.backend.FindPayment(ctx, id)
	if err != nil {
		return nil, err
	}
	if owner, ok := p.owner(string(pay.Method)); p.plugin == "" || !ok || owner != p.plugin {
		return nil, apperror.NotFound("payment not found") // same answer as an unknown id
	}
	return pay, nil
}

func (p *paymentsPort) MarkPaid(ctx context.Context, paymentID, providerRef string, amountMinor int64, currency string) error {
	if !plainText(providerRef, extapi.MaxMethodRefLen) || providerRef == "" {
		return apperror.Validation("provider ref is required (up to 128 characters, no control characters)")
	}
	pay, err := p.load(ctx, paymentID)
	if err != nil {
		return err
	}
	if amountMinor != pay.Amount.Amount() || strings.ToUpper(strings.TrimSpace(currency)) != pay.Amount.Currency() {
		return apperror.Validation("paid amount or currency does not match the payment")
	}
	// apply settles pay and judges the outcome from pay's own state at the time of the call.
	apply := func(pay *payment.Payment) error {
		switch pay.Status() {
		case payment.StatusRefunded:
			return ErrPaymentRefunded
		case payment.StatusCompleted:
			if pay.ProviderRef != providerRef {
				return apperror.Conflict("payment is already paid with a different provider ref")
			}
		}
		wasFailed := pay.Status() == payment.StatusFailed
		outcome, err := p.backend.ApplyPayment(ctx, p.source(), pay, true, providerRef)
		if err != nil {
			return err
		}
		return settledOrError(outcome, wasFailed)
	}
	err = apply(pay)
	if apperror.Is(err, apperror.CodeConflict) && !errors.Is(err, ErrPaymentRefunded) && !errors.Is(err, ErrPaymentNeedsRefund) {
		// Possibly a concurrent update won (optimistic lock). Reload and judge again:
		// if the payment is now completed with this very ref, a retry must succeed,
		// and the settlement is repeated in case the winner died after saving it.
		now, ferr := p.backend.FindPayment(ctx, paymentID)
		if ferr != nil {
			return ferr
		}
		if now.Status() == payment.StatusCompleted && now.ProviderRef == providerRef {
			return apply(now)
		}
	}
	return err
}

// settledOrError turns a settle outcome into the port's answer. Allow-list: any
// outcome not known to leave the payment paid is an error for a failed payment.
func settledOrError(outcome string, wasFailed bool) error {
	switch checkout.LatePaymentOutcome(outcome) {
	case checkout.LatePaymentRefunded:
		return ErrPaymentRefunded
	case checkout.LatePaymentRefundUnavailable:
		return ErrPaymentNeedsRefund
	case checkout.LatePaymentRevived, checkout.LatePaymentCompleted:
		return nil
	}
	if outcome == OutcomeOrderNotPayable {
		return ErrPaymentNeedsRefund
	}
	if wasFailed { // already_processed or anything new: the payment stayed failed
		return apperror.Conflict("payment is failed and could not be settled")
	}
	return nil // accepted, or the payment was already completed
}

func (p *paymentsPort) MarkFailed(ctx context.Context, paymentID, reason string) error {
	pay, err := p.load(ctx, paymentID)
	if err != nil {
		return err
	}
	switch pay.Status() {
	case payment.StatusCompleted, payment.StatusRefunded:
		return apperror.Conflict(fmt.Sprintf("payment is %s and cannot be failed", pay.Status()))
	}
	// A repeat on a failed payment reaches the settle service on purpose: it
	// republishes payment.failed, which heals an event lost after the status was
	// saved (subscribers must be idempotent, as for the webhooks). It does not fail
	// the order or release stock itself: subscribers of payment.failed do.
	_, err = p.backend.ApplyPayment(ctx, p.source(), pay, false, reason)
	if apperror.Is(err, apperror.CodeConflict) {
		// Lost the optimistic lock: if the payment is failed now, that is what was asked.
		now, ferr := p.backend.FindPayment(ctx, paymentID)
		if ferr == nil && now.Status() == payment.StatusFailed {
			return nil
		}
	}
	return err
}

func (p *paymentsPort) Get(ctx context.Context, paymentID string) (*extapi.PaymentView, error) {
	pay, err := p.load(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	return &extapi.PaymentView{
		ID: pay.ID, OrderID: pay.OrderID, Method: string(pay.Method), Status: string(pay.Status()),
		AmountMinor: pay.Amount.Amount(), Currency: pay.Amount.Currency(), ProviderRef: pay.ProviderRef,
	}, nil
}
