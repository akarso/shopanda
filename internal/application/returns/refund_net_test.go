package returns_test

import (
	"context"
	"testing"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1917 (D6): a returned line refunds its share of the order line net.

type amountRefunder struct {
	amounts []int64
	refs    []string
}

func (r *amountRefunder) Refund(_ context.Context, _ string, amount int64, _, reference string) (payment.RefundResult, error) {
	r.amounts = append(r.amounts, amount)
	r.refs = append(r.refs, reference)
	return payment.RefundResult{ProviderRef: "re_net"}, nil
}

// discountedPaidOrder: one line 3 × 400 with a 200 discount (net 1000).
func discountedPaidOrder(t *testing.T) *order.Order {
	t.Helper()
	item, err := order.NewItem("v1", "SKU-1", "Widget", 3, shared.MustNewMoney(400, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(shared.MustNewMoney(200, "EUR")); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	ord, err := order.NewOrder("o1", "c1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	return &ord
}

func newNetRefundService(t *testing.T) (*returnsApp.Service, *amountRefunder) {
	t.Helper()
	pay, err := payment.NewPayment("pay1", "o1", payment.MethodStripe, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewPayment: %v", err)
	}
	_ = pay.Complete("pi_net")
	refunder := &amountRefunder{}
	svc := newService(t, &memOrderRepo{order: discountedPaidOrder(t)}, newMemReturnRepo(),
		&memStockRepo{qty: map[string]int{"v1": 0}}, &memPaymentRepo{payment: &pay}, refunder)
	return svc, refunder
}

func returnAndRefund(t *testing.T, svc *returnsApp.Service, qty int) int64 {
	t.Helper()
	ctx := context.Background()
	ret, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: qty}})
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if _, err := svc.Approve(ctx, ret.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if _, err := svc.Receive(ctx, ret.ID); err != nil {
		t.Fatalf("Receive: %v", err)
	}
	ret, err = svc.Refund(ctx, ret.ID)
	if err != nil {
		t.Fatalf("Refund: %v", err)
	}
	total, err := ret.TotalAmount()
	if err != nil {
		t.Fatalf("TotalAmount: %v", err)
	}
	return total.Amount()
}

func TestRefund_PartialReturnRefundsRoundedNetShare(t *testing.T) {
	svc, refunder := newNetRefundService(t)
	got := returnAndRefund(t, svc, 1)
	// 1000 × 1/3 = 333.33 → 333 (not the gross unit price 400).
	if got != 333 || len(refunder.amounts) != 1 || refunder.amounts[0] != 333 {
		t.Fatalf("refund = %d, provider = %v, want 333", got, refunder.amounts)
	}
}

func TestRefund_ThreeSingleUnitReturnsRefundLineNet(t *testing.T) {
	svc, refunder := newNetRefundService(t)
	for i := 0; i < 3; i++ {
		returnAndRefund(t, svc, 1)
	}
	var sum int64
	for _, a := range refunder.amounts {
		sum += a
	}
	if len(refunder.amounts) != 3 || sum != 1000 {
		t.Fatalf("provider refunds = %v (sum %d), want 3 refunds summing to the line net 1000", refunder.amounts, sum)
	}
	if refunder.amounts[2] != 334 {
		t.Fatalf("last refund = %d, want the remainder 334", refunder.amounts[2])
	}
}

func TestRefund_RejectedReturnFreesItsShare(t *testing.T) {
	svc, refunder := newNetRefundService(t)
	ctx := context.Background()
	ret, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if _, err := svc.Reject(ctx, ret.ID); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got := returnAndRefund(t, svc, 3); got != 1000 || refunder.amounts[0] != 1000 {
		t.Fatalf("full return after a rejected one = %d, want 1000", got)
	}
}

// PR-1922 (F10): each return refund is named by its return id, so two returns
// of the same value reach the provider as two refunds.
func TestRefund_SameValueReturnsSendDistinctReferences(t *testing.T) {
	svc, refunder := newNetRefundService(t)
	ctx := context.Background()
	var ids []string
	for i := 0; i < 2; i++ {
		ret, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
		if err != nil {
			t.Fatalf("RequestReturn: %v", err)
		}
		if _, err := svc.Approve(ctx, ret.ID); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		if _, err := svc.Receive(ctx, ret.ID); err != nil {
			t.Fatalf("Receive: %v", err)
		}
		if _, err := svc.Refund(ctx, ret.ID); err != nil {
			t.Fatalf("Refund: %v", err)
		}
		ids = append(ids, ret.ID)
	}
	if len(refunder.amounts) != 2 || refunder.amounts[0] != refunder.amounts[1] {
		t.Fatalf("amounts = %v, want two equal refunds", refunder.amounts)
	}
	if len(refunder.refs) != 2 || refunder.refs[0] != ids[0] || refunder.refs[1] != ids[1] || ids[0] == ids[1] {
		t.Fatalf("references = %v, want the return ids %v", refunder.refs, ids)
	}
}
