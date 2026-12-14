package paymentsettle

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

const (
	staffMarkPaidSource   = "admin.payment_mark_paid"
	staffMarkFailedSource = "admin.payment_mark_failed"
	maxStaffReference     = 128
)

// PaymentFinder loads one payment.
type PaymentFinder interface {
	FindByID(ctx context.Context, id string) (*payment.Payment, error)
}

// OrderFinder loads one order.
type OrderFinder interface {
	FindByID(ctx context.Context, id string) (*order.Order, error)
}

// Staff settles plugin payments by hand: the provider confirmed outside the
// shop, or the plugin that owns the method is gone. Core methods (manual,
// Stripe) are refused; only pending payments are settled.
type Staff struct {
	payments PaymentFinder
	orders   OrderFinder
	settle   *Service
}

// NewStaff returns the staff settle service. settle needs an order settler.
func NewStaff(payments PaymentFinder, orders OrderFinder, settle *Service) *Staff {
	return &Staff{payments: payments, orders: orders, settle: settle}
}

// SettleableByHand reports whether staff may mark p paid or failed.
func SettleableByHand(p *payment.Payment) bool {
	return p != nil && p.Status() == payment.StatusPending && !p.Method.IsCore()
}

// MarkPaid completes a pending plugin payment with the staff's reference
// (provider or bank transaction id) for its stored amount, then pays the order
// as a provider callback would.
func (s *Staff) MarkPaid(ctx context.Context, paymentID, reference string) (*payment.Payment, error) {
	reference = strings.TrimSpace(reference)
	if err := checkStaffReference(reference); err != nil {
		return nil, err
	}
	p, err := s.load(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	o, err := s.orders.FindByID(ctx, p.OrderID)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, apperror.Conflict("order of the payment not found")
	}
	if st := o.Status(); st != order.OrderStatusPending && st != order.OrderStatusConfirmed {
		return nil, apperror.Conflict(fmt.Sprintf("order is %s and cannot take the payment", st))
	}
	res, err := s.settle.ApplyResult(ctx, staffMarkPaidSource, p, true, reference)
	if err != nil {
		return nil, err
	}
	if res.OrderNotPayable {
		return nil, apperror.Conflict("payment is marked paid but the order could not take it; refund it at the provider")
	}
	return p, nil
}

// MarkFailed fails a pending plugin payment; payment.failed then fails the
// order and gives back stock, coupon use and store credit.
func (s *Staff) MarkFailed(ctx context.Context, paymentID string) (*payment.Payment, error) {
	p, err := s.load(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	if _, err := s.settle.Apply(ctx, staffMarkFailedSource, p, false, ""); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Staff) load(ctx context.Context, paymentID string) (*payment.Payment, error) {
	p, err := s.payments.FindByID(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, apperror.NotFound("payment not found")
	}
	if p.Method.IsCore() {
		return nil, apperror.Validation(fmt.Sprintf("%s payments are not settled by hand here", p.Method))
	}
	if p.Status() != payment.StatusPending {
		return nil, apperror.Conflict(fmt.Sprintf("payment is %s; only a pending payment is settled by hand", p.Status()))
	}
	return p, nil
}

func checkStaffReference(ref string) error {
	if ref == "" {
		return apperror.Validation("reference is required")
	}
	if len([]rune(ref)) > maxStaffReference {
		return apperror.Validation(fmt.Sprintf("reference is longer than %d characters", maxStaffReference))
	}
	for _, r := range ref {
		if unicode.IsControl(r) {
			return apperror.Validation("reference must not contain control characters")
		}
	}
	return nil
}
