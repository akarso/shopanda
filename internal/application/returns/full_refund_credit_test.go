package returns_test

import (
	"context"
	"io"
	"testing"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-2104 (FU04): the admin full refund outside returns gives back the store
// credit the order used, minus what refunded returns already gave back.

func TestFullRefundCredit_WholeStoreCredit(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	ctx := context.Background()
	c, err := f.svc.FullRefundCredit(ctx, "o1")
	if err != nil {
		t.Fatalf("FullRefundCredit: %v", err)
	}
	if c.Amount.Amount() != 400 || c.CustomerID != "c1" || c.OrderID != "o1" {
		t.Fatalf("credit = %+v, want 400 to c1 for o1", c)
	}
	if err := f.svc.RestoreFullRefundCredit(ctx, c, "pay1"); err != nil {
		t.Fatalf("RestoreFullRefundCredit: %v", err)
	}
	if f.credits.byKey["full-refund:pay1"] != 400 || f.credits.customer != "c1" {
		t.Fatalf("store credit = %v to %q, want 400 to c1 under full-refund:pay1", f.credits.byKey, f.credits.customer)
	}
}

func TestFullRefundCredit_MinusRefundedReturns(t *testing.T) {
	// A half return gave back 200 of the 400 store credit.
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	assertSplit(t, refundSplit(t, f, 1), 300, 200)
	c, err := f.svc.FullRefundCredit(context.Background(), "o1")
	if err != nil {
		t.Fatalf("FullRefundCredit: %v", err)
	}
	if c.Amount.Amount() != 200 {
		t.Fatalf("credit = %d, want 200", c.Amount.Amount())
	}
}

func TestFullRefundCredit_NoStoreCreditNoCall(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 0), 1000, payment.MethodStripe)
	ctx := context.Background()
	c, err := f.svc.FullRefundCredit(ctx, "o1")
	if err != nil {
		t.Fatalf("FullRefundCredit: %v", err)
	}
	if !c.Amount.IsZero() || c.Amount.Currency() != "EUR" {
		t.Fatalf("credit = %v, want 0 EUR", c.Amount)
	}
	if err := f.svc.RestoreFullRefundCredit(ctx, c, "pay1"); err != nil {
		t.Fatalf("RestoreFullRefundCredit: %v", err)
	}
	if f.credits.calls != 0 {
		t.Fatalf("credit calls = %d, want 0", f.credits.calls)
	}
}

func TestFullRefundCredit_GuestOrderRefused(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "", 2, 500, 0, 400), 600, payment.MethodStripe)
	if _, err := f.svc.FullRefundCredit(context.Background(), "o1"); err == nil || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err = %v, want validation error", err)
	}
}

func TestFullRefundCredit_StoreCreditNotWired(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "info")
	svc := returnsApp.NewService(newCopyingReturnRepo(), &memOrderRepo{order: creditOrder(t, "c1", 2, 500, 0, 400)},
		&memStockRepo{}, memVariantRepo{}, &memPaymentRepo{}, nil, event.NewBus(log), log)
	if _, err := svc.FullRefundCredit(context.Background(), "o1"); err == nil {
		t.Fatal("store credit owed but not wired: want error")
	}
}

func TestFullRefundCredit_OrderNotFound(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	f.orders.order = nil
	if _, err := f.svc.FullRefundCredit(context.Background(), "o1"); err == nil || !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}
