package checkout_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// fakeCouponUsage counts uses in memory against one limit (0 = unlimited).
type fakeCouponUsage struct {
	limit    int
	count    int
	consumed []string
	released []string
	err      error
}

func (f *fakeCouponUsage) UsageWithTx(*sql.Tx) promotion.CouponUsageRepository { return f }

func (f *fakeCouponUsage) ConsumeUse(_ context.Context, code string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.limit > 0 && f.count >= f.limit {
		return false, nil
	}
	f.count++
	f.consumed = append(f.consumed, code)
	return true, nil
}

func (f *fakeCouponUsage) ReleaseOrderUse(_ context.Context, orderID string) (bool, error) {
	f.released = append(f.released, orderID)
	return true, nil
}

func couponCheckoutContext(t *testing.T, code string) *checkout.Context {
	t.Helper()
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	attachCreateOrderInput(cctx)
	cctx.Cart = cartWithItems037(t, "cust-1", "v1")
	if code != "" {
		if err := cctx.Cart.ApplyCoupon(code); err != nil {
			t.Fatalf("ApplyCoupon: %v", err)
		}
	}
	cctx.SetMeta("pricing", pricingContext037(t, "v1"))
	return cctx
}

func TestCreateOrderStep_CouponUsedUp_NoOrderAndCreditRestored(t *testing.T) {
	orders := &bindableOrderRepo{}
	credits := &restoreOnlyStoreCredit{mockStoreCreditService: mockStoreCreditService{balance: 1500}}
	usage := &fakeCouponUsage{limit: 1, count: 1}
	step := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, credits, nil, idleProducts(), idleComponents(), idlePrices()).
		WithCouponUsage(usage, assignmentTestDB())

	cctx := couponCheckoutContext(t, " save10 ")
	cctx.Input.StoreCreditAmount = 1000
	err := step.Execute(context.Background(), cctx)
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeConflict || appErr.Message != checkout.CouponNoLongerAvailableMessage {
		t.Fatalf("err = %v, want conflict %q", err, checkout.CouponNoLongerAvailableMessage)
	}
	if orders.saved != nil {
		t.Fatal("order saved with a used-up coupon")
	}
	if len(credits.issued) != 1 || credits.issued[0] != 1000 {
		t.Fatalf("issued = %v, want store credit restored", credits.issued)
	}
}

func TestCreateOrderStep_CouponConsumedAndRecordedOnOrder(t *testing.T) {
	orders := &bindableOrderRepo{}
	usage := &fakeCouponUsage{limit: 1}
	step := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, nil, nil, idleProducts(), idleComponents(), idlePrices()).
		WithCouponUsage(usage, assignmentTestDB())

	if err := step.Execute(context.Background(), couponCheckoutContext(t, " save10 ")); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(usage.consumed) != 1 || usage.consumed[0] != "SAVE10" {
		t.Fatalf("consumed = %v, want [SAVE10]", usage.consumed)
	}
	if orders.saved == nil || orders.saved.CouponCode != "SAVE10" {
		t.Fatalf("saved order = %+v, want coupon SAVE10", orders.saved)
	}
}

func TestCreateOrderStep_NoCoupon_NothingConsumed(t *testing.T) {
	orders := &bindableOrderRepo{}
	usage := &fakeCouponUsage{}
	step := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, nil, nil, idleProducts(), idleComponents(), idlePrices()).
		WithCouponUsage(usage, assignmentTestDB())

	if err := step.Execute(context.Background(), couponCheckoutContext(t, "")); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(usage.consumed) != 0 {
		t.Fatalf("consumed = %v, want none", usage.consumed)
	}
	if orders.saved == nil || orders.saved.CouponCode != "" {
		t.Fatalf("saved order = %+v, want no coupon", orders.saved)
	}
}

func TestCreateOrderStep_CouponWithoutTxFailsClosed(t *testing.T) {
	orders := &mockOrderRepo{}
	usage := &fakeCouponUsage{}
	step := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, nil, nil, idleProducts(), idleComponents(), idlePrices()).
		WithCouponUsage(usage, nil)

	err := step.Execute(context.Background(), couponCheckoutContext(t, "SAVE10"))
	if err == nil || !strings.Contains(err.Error(), "shared transaction") {
		t.Fatalf("err = %v, want shared transaction", err)
	}
	if orders.saved != nil || len(usage.consumed) != 0 {
		t.Fatalf("saved = %v consumed = %v, want nothing", orders.saved, usage.consumed)
	}
}

func TestCouponUseReleaser_HandleOrderFailed(t *testing.T) {
	usage := &fakeCouponUsage{}
	h := checkout.NewCouponUseReleaser(usage, testLogger())

	evt := event.New(order.EventOrderFailed, "test", order.OrderStatusChangedData{OrderID: " order-1 "})
	if err := h.HandleOrderFailed(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderFailed: %v", err)
	}
	if len(usage.released) != 1 || usage.released[0] != "order-1" {
		t.Fatalf("released = %v, want [order-1]", usage.released)
	}
	if err := h.HandleOrderFailed(context.Background(), event.New(order.EventOrderFailed, "test", "bad")); err == nil {
		t.Fatal("want error for unexpected event data")
	}
	if err := h.HandleOrderFailed(context.Background(), event.New(order.EventOrderFailed, "test", order.OrderStatusChangedData{})); err == nil {
		t.Fatal("want error for missing order id")
	}
}
