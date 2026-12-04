package cart_test

import (
	"context"
	"testing"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
)

// PR-1903: a cart closed by checkout is never reused.

func TestService_EnsureActiveCart_CheckedOutOnlyCartCreatesNewEmptyCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	closed, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := svc.AddItem(ctx, closed.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	stored, _ := carts.FindByID(ctx, closed.ID)
	if err := stored.Checkout(); err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if err := carts.Save(ctx, stored); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := svc.EnsureActiveCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("EnsureActiveCart: %v", err)
	}
	if got.ID == closed.ID {
		t.Fatal("EnsureActiveCart returned the checked-out cart")
	}
	if !got.IsActive() || got.ItemCount() != 0 {
		t.Fatalf("new cart active=%v items=%d, want active and empty", got.IsActive(), got.ItemCount())
	}
}

func TestService_ClaimGuestCart_CheckedOutGuestCartIsNotMerged(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	customerCart, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart customer: %v", err)
	}
	guest, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := svc.AddItem(ctx, guest.ID, "", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}
	stored, _ := carts.FindByID(ctx, guest.ID)
	if err := stored.Checkout(); err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if err := carts.Save(ctx, stored); err != nil {
		t.Fatalf("Save: %v", err)
	}

	claimed, err := svc.ClaimGuestCartResult(ctx, guest.ID, "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestCartResult: %v", err)
	}
	if claimed != nil {
		t.Fatalf("claimed = %+v, want nil for a checked-out guest cart", claimed)
	}
	after, _ := carts.FindByID(ctx, customerCart.ID)
	if after.ItemCount() != 0 {
		t.Fatalf("customer cart items = %d, want 0 (ordered lines must not be merged)", after.ItemCount())
	}
	guestAfter, _ := carts.FindByID(ctx, guest.ID)
	if guestAfter == nil || guestAfter.CustomerID != "" || guestAfter.IsActive() {
		t.Fatalf("guest cart changed: %+v", guestAfter)
	}
}
