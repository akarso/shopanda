package inventory

import (
	"context"
	"time"
)

// OrderPaymentWindow is how long a checkout's reservations stay held once
// the order is saved. Within it, order.paid confirms them and order.failed
// releases them. After it, the expiry sweep releases the hold of an unpaid
// order and confirms the hold of a paid one.
const OrderPaymentWindow = 24 * time.Hour

// OrderReservationRepository links reservations to an order and settles them
// when the order is paid or fails. It is separate from ReservationRepository
// so the existing reservation mocks do not change.
type OrderReservationRepository interface {
	// LinkToOrder sets order_id and expires_at on each listed reservation
	// that is still active and not linked to another order. Re-linking the
	// same order is allowed (idempotent across a create_order resume).
	// Returns how many reservations were linked. A count lower than the
	// number of ids means some holds are no longer active (stock returned).
	LinkToOrder(ctx context.Context, orderID string, reservationIDs []string, expiresAt time.Time) (int, error)

	// ConfirmForOrder marks the order's active reservations confirmed
	// without changing stock. Returns how many changed; 0 on a repeat call.
	ConfirmForOrder(ctx context.Context, orderID string) (int, error)

	// ReleaseForOrder marks the order's active reservations released and
	// restores their quantity to stock in one transaction. Returns one
	// entry per reservation released; empty on a repeat call.
	ReleaseForOrder(ctx context.Context, orderID string) ([]ReleasedReservation, error)
}
