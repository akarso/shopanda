package order_test

import (
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/id"
)

func newSettleOrder(t *testing.T, status order.OrderStatus) order.Order {
	t.Helper()
	o, err := order.NewOrder(id.New(), "cust-1", "", "EUR", []order.Item{validItem(t)})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetStatusFromDB(string(status)); err != nil {
		t.Fatalf("SetStatusFromDB: %v", err)
	}
	o.UpdatedAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	return o
}

func TestOrder_SettlePayment_FromPayableStatuses(t *testing.T) {
	for _, from := range []order.OrderStatus{order.OrderStatusPending, order.OrderStatusConfirmed} {
		t.Run(string(from), func(t *testing.T) {
			o := newSettleOrder(t, from)
			before := o.UpdatedAt
			if err := o.SettlePayment(); err != nil {
				t.Fatalf("SettlePayment: %v", err)
			}
			if o.Status() != order.OrderStatusPaid {
				t.Fatalf("Status = %q, want paid", o.Status())
			}
			if !o.UpdatedAt.After(before) {
				t.Fatalf("UpdatedAt not advanced: %v", o.UpdatedAt)
			}
		})
	}
}

func TestOrder_SettlePayment_RejectsOtherStatuses(t *testing.T) {
	for _, from := range []order.OrderStatus{order.OrderStatusPaid, order.OrderStatusFailed, order.OrderStatusCancelled} {
		t.Run(string(from), func(t *testing.T) {
			o := newSettleOrder(t, from)
			before := o.UpdatedAt
			if err := o.SettlePayment(); err == nil {
				t.Fatal("expected error")
			}
			if o.Status() != from {
				t.Fatalf("Status = %q, want %q", o.Status(), from)
			}
			if !o.UpdatedAt.Equal(before) {
				t.Fatalf("UpdatedAt changed: %v", o.UpdatedAt)
			}
		})
	}
}

func TestOrder_MarkPaid_StillRequiresConfirmed(t *testing.T) {
	o := newSettleOrder(t, order.OrderStatusPending)
	if err := o.MarkPaid(); err == nil {
		t.Fatal("MarkPaid on pending must still fail")
	}
}
