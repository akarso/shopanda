package order_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/customer"
	domainOrder "github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/jwt/jwttest"
)

type stubCustomerFinder struct{ byID map[string]*customer.Customer }

func (s stubCustomerFinder) FindByID(_ context.Context, id string) (*customer.Customer, error) {
	return s.byID[id], nil
}

type recordingVoucherLinker struct{ linked map[string]string }

func (r *recordingVoucherLinker) LinkCustomer(_ context.Context, orderID, customerID string) error {
	r.linked[orderID] = customerID
	return nil
}

func newExistingClaimFixture(t *testing.T, verified bool) (*order.LinkOrderService, *mockOrderRepository, *recordingVoucherLinker) {
	t.Helper()
	repo := newMockOrderRepository()
	issuer, err := jwt.NewIssuer(jwttest.TestSecret, time.Hour)
	if err != nil {
		t.Fatalf("NewIssuer: %v", err)
	}
	c, err := customer.NewCustomer("cust-1", "Buyer@Example.com")
	if err != nil {
		t.Fatalf("NewCustomer: %v", err)
	}
	if verified {
		c.MarkEmailVerified()
	}
	vouchers := &recordingVoucherLinker{linked: map[string]string{}}
	svc := order.NewLinkOrderService(repo, &mockOrderAuther{}, issuer).
		WithVouchers(vouchers).
		WithCustomers(stubCustomerFinder{byID: map[string]*customer.Customer{"cust-1": &c}})
	return svc, repo, vouchers
}

func TestLinkOrderService_ClaimGuestOrdersForCustomer_LinksVerifiedEmailOrders(t *testing.T) {
	svc, repo, vouchers := newExistingClaimFixture(t, true)
	ctx := context.Background()
	mine1 := mustNewTestGuestOrder(t, "buyer@example.com")
	mine2 := mustNewTestGuestOrder(t, "BUYER@example.com")
	other := mustNewTestGuestOrder(t, "other@example.com")
	for _, o := range []*domainOrder.Order{&mine1, &mine2, &other} {
		if err := repo.Save(ctx, o); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}

	n, err := svc.ClaimableGuestOrderCount(ctx, "cust-1")
	if err != nil || n != 2 {
		t.Fatalf("ClaimableGuestOrderCount = %d, %v; want 2", n, err)
	}

	linked, err := svc.ClaimGuestOrdersForCustomer(ctx, "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestOrdersForCustomer: %v", err)
	}
	if linked != 2 {
		t.Fatalf("linked = %d, want 2", linked)
	}
	for _, id := range []string{mine1.ID, mine2.ID} {
		got, _ := repo.FindByID(ctx, id)
		if got.CustomerID != "cust-1" {
			t.Errorf("order %s customer = %q, want cust-1", id, got.CustomerID)
		}
		if vouchers.linked[id] != "cust-1" {
			t.Errorf("vouchers for %s not stamped", id)
		}
	}
	if got, _ := repo.FindByID(ctx, other.ID); got.CustomerID != "" {
		t.Errorf("other order linked to %q", got.CustomerID)
	}

	// Idempotent: a second claim links nothing and is not an error.
	again, err := svc.ClaimGuestOrdersForCustomer(ctx, "cust-1")
	if err != nil || again != 0 {
		t.Fatalf("second claim = %d, %v; want 0, nil", again, err)
	}
	if n, _ := svc.ClaimableGuestOrderCount(ctx, "cust-1"); n != 0 {
		t.Fatalf("count after claim = %d, want 0", n)
	}
}

func TestLinkOrderService_ClaimGuestOrdersForCustomer_UnverifiedRefused(t *testing.T) {
	svc, repo, _ := newExistingClaimFixture(t, false)
	ctx := context.Background()
	o := mustNewTestGuestOrder(t, "buyer@example.com")
	if err := repo.Save(ctx, &o); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if n, err := svc.ClaimableGuestOrderCount(ctx, "cust-1"); err != nil || n != 0 {
		t.Fatalf("count for unverified = %d, %v; want 0, nil", n, err)
	}
	_, err := svc.ClaimGuestOrdersForCustomer(ctx, "cust-1")
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeForbidden {
		t.Fatalf("err = %v, want forbidden", err)
	}
	if got, _ := repo.FindByID(ctx, o.ID); got.CustomerID != "" {
		t.Fatalf("order linked for unverified email: %q", got.CustomerID)
	}
}

func TestLinkOrderService_ClaimGuestOrdersForCustomer_UnknownCustomer(t *testing.T) {
	svc, _, _ := newExistingClaimFixture(t, true)
	if _, err := svc.ClaimGuestOrdersForCustomer(context.Background(), "nobody"); err == nil {
		t.Fatal("expected error for unknown customer")
	}
}
