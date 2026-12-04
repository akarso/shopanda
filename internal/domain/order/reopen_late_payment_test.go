package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
)

// PR-1920: a failed order goes back to pending only for a late payment;
// SettlePayment then makes it paid.
func TestOrder_ReopenForLatePayment(t *testing.T) {
	o := newSettleOrder(t, order.OrderStatusFailed)
	before := o.UpdatedAt
	if err := o.ReopenForLatePayment(); err != nil {
		t.Fatalf("ReopenForLatePayment: %v", err)
	}
	if o.Status() != order.OrderStatusPending {
		t.Fatalf("status = %q, want pending", o.Status())
	}
	if !o.UpdatedAt.After(before) {
		t.Fatalf("UpdatedAt not advanced")
	}
	if err := o.SettlePayment(); err != nil {
		t.Fatalf("SettlePayment after reopen: %v", err)
	}
	if o.Status() != order.OrderStatusPaid {
		t.Fatalf("status = %q, want paid", o.Status())
	}
}

func TestOrder_ReopenForLatePayment_OnlyFromFailed(t *testing.T) {
	for _, from := range []order.OrderStatus{
		order.OrderStatusPending, order.OrderStatusConfirmed, order.OrderStatusPaid, order.OrderStatusCancelled,
	} {
		t.Run(string(from), func(t *testing.T) {
			o := newSettleOrder(t, from)
			if err := o.ReopenForLatePayment(); err == nil {
				t.Fatalf("ReopenForLatePayment from %q: want error", from)
			}
			if o.Status() != from {
				t.Fatalf("status = %q, want unchanged %q", o.Status(), from)
			}
		})
	}
}
