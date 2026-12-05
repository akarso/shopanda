package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/assignment"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
)

var _ order.LatePaymentReviver = (*LatePaymentRepo)(nil)

// LatePaymentRepo revives a failed order whose failed payment succeeded
// late (PR-1920) in one transaction. It reuses the reservation, store
// credit, coupon and order status SQL of the other repositories, bound to
// that transaction.
type LatePaymentRepo struct {
	db *sql.DB
}

// NewLatePaymentRepo returns a LatePaymentRepo backed by db.
func NewLatePaymentRepo(db *sql.DB) (*LatePaymentRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewLatePaymentRepo: nil *sql.DB")
	}
	return &LatePaymentRepo{db: db}, nil
}

// ReviveForLatePayment implements order.LatePaymentReviver. Lock order:
// payment row, order row, stock rows (by variant), store credit account,
// coupon row.
func (r *LatePaymentRepo) ReviveForLatePayment(ctx context.Context, rv order.LatePaymentRevival) (order.LatePaymentRevivalResult, error) {
	var result order.LatePaymentRevivalResult
	o := rv.Order
	if o == nil {
		return result, fmt.Errorf("late_payment_repo: order must not be nil")
	}
	if strings.TrimSpace(rv.PaymentID) == "" {
		return result, fmt.Errorf("late_payment_repo: payment id must not be empty")
	}
	if rv.PaymentStatus != string(payment.StatusCompleted) || o.Status() != order.OrderStatusPending {
		return result, fmt.Errorf("late_payment_repo: want payment completed and order pending, got %q and %q", rv.PaymentStatus, o.Status())
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return result, fmt.Errorf("late_payment_repo: begin tx: %w", err)
	}
	defer tx.Rollback()

	// Guarded transitions: a concurrent or repeated revive (or refund
	// claim) finds the payment no longer failed and stops here.
	const payQ = `UPDATE payments
		SET status = $1, provider_ref = COALESCE(NULLIF($2, ''), provider_ref), updated_at = $3
		WHERE id = $4 AND status = 'failed'`
	res, err := tx.ExecContext(ctx, payQ, rv.PaymentStatus, rv.PaymentProviderRef, rv.PaymentUpdatedAt, rv.PaymentID)
	if err != nil {
		return result, fmt.Errorf("late_payment_repo: complete payment: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return result, fmt.Errorf("late_payment_repo: complete payment rows affected: %w", err)
	} else if n == 0 {
		return result, order.ErrLatePaymentResolved
	}
	reopened, err := (&OrderRepo{db: r.db, tx: tx}).UpdateStatusIf(ctx, o, order.OrderStatusFailed)
	if err != nil {
		return result, fmt.Errorf("late_payment_repo: reopen order: %w", err)
	}
	if !reopened {
		return result, order.ErrLatePaymentResolved
	}

	if err := refuseAssignmentLines(ctx, tx, o); err != nil {
		return result, err
	}

	now := time.Now().UTC()
	result.Reserved, err = reserveAgainForOrderTx(ctx, tx, o.ID, now)
	if err != nil {
		return result, err
	}

	if rv.StoreCredit.Currency() != "" && rv.StoreCredit.Amount() > 0 {
		if err := retakeCreditTx(ctx, tx, o.CustomerID, o.ID, rv.StoreCredit, rv.CreditRestore, rv.CreditRetake); err != nil {
			return result, err
		}
	}

	coupons := &CouponRepo{db: r.db, tx: tx}
	result.CouponCode, result.CouponCounted, result.CouponExhausted, err = coupons.recountOrderUse(ctx, o.ID)
	if err != nil {
		return result, err
	}

	if err := tx.Commit(); err != nil {
		return order.LatePaymentRevivalResult{}, fmt.Errorf("late_payment_repo: commit: %w", err)
	}
	return result, nil
}

// refuseAssignmentLines returns a refusal when any line of the order has
// product assignment rows (tickets/units). The failed payment revoked them;
// re-granting is not attempted (PR-1920), so the payment is refunded.
func refuseAssignmentLines(ctx context.Context, tx *sql.Tx, o *order.Order) error {
	items := o.Items()
	units := make([]string, 0, len(items))
	for _, item := range items {
		if u := assignment.UnitID(o.ID, item.VariantID); u != "" {
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return nil
	}
	var has bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM product_assignments WHERE child_order_item_id = ANY($1))`,
		units,
	).Scan(&has)
	if err != nil {
		return fmt.Errorf("late_payment_repo: check assignment lines: %w", err)
	}
	if has {
		return &order.ReviveRefusedError{Reason: order.ReviveRefusedAssignmentLines}
	}
	return nil
}
