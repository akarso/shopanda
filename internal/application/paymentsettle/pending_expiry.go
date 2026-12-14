package paymentsettle

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

const (
	// PendingExpiryInterval is how often serve looks for expired plugin payments.
	PendingExpiryInterval = 15 * time.Minute
	// PendingExpiryBatch is the number of payments read per query.
	PendingExpiryBatch = 100

	pendingExpirySource = "payment.pending_expiry"
)

// ExpiredPendingLister lists plugin payments whose order still waits after
// the payment window.
type ExpiredPendingLister interface {
	ListExpiredPending(ctx context.Context, methods []string, createdBefore time.Time, limit int) ([]*payment.Payment, error)
}

// PendingExpiry fails plugin payments still pending after the order payment
// window (inventory.OrderPaymentWindow, 24 h). payment.failed then fails the
// order and gives back stock, coupon use and store credit. A failed payment
// whose order is still pending gets payment.failed again.
type PendingExpiry struct {
	payments ExpiredPendingLister
	settle   *Service
	methods  func() []string
	now      func() time.Time
	log      logger.Logger
}

// NewPendingExpiry returns the sweep. methods returns the payment method
// codes registered by plugins.
func NewPendingExpiry(payments ExpiredPendingLister, settle *Service, methods func() []string, log logger.Logger) *PendingExpiry {
	return &PendingExpiry{payments: payments, settle: settle, methods: methods, now: time.Now, log: log}
}

// WithClock sets the clock (tests).
func (e *PendingExpiry) WithClock(now func() time.Time) *PendingExpiry {
	e.now = now
	return e
}

// Run calls RunOnce every interval until ctx is done.
func (e *PendingExpiry) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := e.RunOnce(ctx); err != nil && ctx.Err() == nil {
				e.log.Error("payment.pending_expiry.failed", err, nil)
			}
		}
	}
}

// RunOnce fails the expired payments and returns how many it handled. A
// payment the provider settled meanwhile is skipped. After an error the
// sweep stops at the end of the batch; the next run retries.
func (e *PendingExpiry) RunOnce(ctx context.Context) (int, error) {
	methods := append([]string(nil), e.methods()...)
	if len(methods) == 0 {
		return 0, nil
	}
	sort.Strings(methods)
	before := e.now().Add(-inventory.OrderPaymentWindow)
	handled := 0
	for {
		batch, err := e.payments.ListExpiredPending(ctx, methods, before, PendingExpiryBatch)
		if err != nil {
			return handled, err
		}
		var errs []error
		for _, p := range batch {
			done, err := e.expire(ctx, p)
			if err != nil {
				errs = append(errs, err)
			}
			if done {
				handled++
			}
		}
		if len(errs) > 0 {
			return handled, errors.Join(errs...)
		}
		if len(batch) < PendingExpiryBatch {
			return handled, nil
		}
	}
}

func (e *PendingExpiry) expire(ctx context.Context, p *payment.Payment) (bool, error) {
	fields := map[string]interface{}{
		"payment_id": p.ID,
		"order_id":   p.OrderID,
		"method":     string(p.Method),
		"status":     string(p.Status()),
		"created_at": p.CreatedAt,
	}
	_, err := e.settle.Apply(ctx, pendingExpirySource, p, false, "")
	if apperror.Is(err, apperror.CodeConflict) {
		e.log.Info("payment.pending_expiry.skipped", fields)
		return false, nil
	}
	if err != nil {
		e.log.Error("payment.pending_expiry.payment_failed", err, fields)
		return false, err
	}
	e.log.Info("payment.pending_expired", fields)
	return true, nil
}
