package order

import (
	"context"
	"errors"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// ErrLatePaymentResolved means another caller already resolved the late
// payment: the payment is no longer failed or the order is no longer
// failed when the revive transaction locks them (PR-1920).
var ErrLatePaymentResolved = errors.New("order: late payment already resolved")

// Reasons a late-payment revive is refused. The payment is then refunded.
const (
	ReviveRefusedStock           = "insufficient_stock"
	ReviveRefusedStoreCredit     = "insufficient_store_credit"
	ReviveRefusedAssignmentLines = "assignment_lines"
)

// ReviveRefusedError means the failed order cannot take back what it
// gave up when it failed (stock, store credit) or holds lines that are not
// re-granted (tickets/units). Nothing was changed.
type ReviveRefusedError struct {
	Reason string
	Detail string
}

func (e *ReviveRefusedError) Error() string {
	if e.Detail == "" {
		return "order: late payment revive refused: " + e.Reason
	}
	return "order: late payment revive refused: " + e.Reason + ": " + e.Detail
}

// StoreCreditLedgerKey is one store credit ledger entry by idempotency key
// and note.
type StoreCreditLedgerKey struct {
	Key  string
	Note string
}

// LatePaymentRevival is what LatePaymentReviver persists in one
// transaction. Order is already moved failed → pending
// (ReopenForLatePayment); the payment fields come from a payment already
// moved failed → completed (CompleteAfterFailure).
type LatePaymentRevival struct {
	Order              *Order
	PaymentID          string
	PaymentStatus      string
	PaymentProviderRef string
	PaymentUpdatedAt   time.Time
	// StoreCredit is the credit to take again (the order's
	// StoreCreditApplied). Zero or unset skips the credit step.
	StoreCredit shared.Money
	// CreditRestore is the ledger entry the failed-payment compensation
	// writes. When it is missing, the revive writes it first, so a late
	// compensation run becomes a no-op instead of giving the credit back.
	CreditRestore StoreCreditLedgerKey
	// CreditRetake is the redeem entry for this revive.
	CreditRetake StoreCreditLedgerKey
}

// LatePaymentRevivalResult reports what the revive took back.
type LatePaymentRevivalResult struct {
	// Reserved is how many reservations were held again (confirmed).
	Reserved int
	// CouponCode is the order's coupon ("" when none).
	CouponCode string
	// CouponCounted is true when the use given back at failure was counted
	// again. CouponExhausted is true when it could not be (used up,
	// inactive or deleted); the revive still succeeds.
	CouponCounted   bool
	CouponExhausted bool
}

// LatePaymentReviver revives a failed order whose failed payment succeeded
// late (PR-1920), all or nothing in one transaction:
//   - payment failed → completed and order failed → pending (both guarded
//     by the stored status; a lost guard is ErrLatePaymentResolved);
//   - the order's released reservations are held again (conditional stock
//     decrement, linked to the order, confirmed);
//   - store credit is taken again;
//   - a coupon use given back at failure is counted again when the coupon
//     allows it.
//
// Missing stock or credit, or assignment lines on the order, return
// *ReviveRefusedError and change nothing.
type LatePaymentReviver interface {
	ReviveForLatePayment(ctx context.Context, r LatePaymentRevival) (LatePaymentRevivalResult, error)
}
