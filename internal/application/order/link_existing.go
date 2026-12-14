package order

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// customerFinder loads the signed-in customer for an existing-account claim.
type customerFinder interface {
	FindByID(ctx context.Context, id string) (*customer.Customer, error)
}

// WithCustomers enables claiming guest orders into an existing account.
func (s *LinkOrderService) WithCustomers(c customerFinder) *LinkOrderService {
	if s == nil {
		return nil
	}
	s.customers = c
	return s
}

// ClaimableGuestOrderCount returns how many unclaimed guest orders carry the
// customer's email. It is 0 while the email is not verified.
func (s *LinkOrderService) ClaimableGuestOrderCount(ctx context.Context, customerID string) (int, error) {
	email, err := s.verifiedCustomerEmail(ctx, customerID)
	if err != nil || email == "" {
		return 0, err
	}
	guestOrders, err := s.orders.FindByContactEmail(ctx, email)
	if err != nil {
		return 0, fmt.Errorf("link order service: find guest orders: %w", err)
	}
	return len(guestOrders), nil
}

// ClaimGuestOrdersForCustomer links every unclaimed guest order whose contact
// email equals the signed-in customer's verified email (same atomic link and
// voucher stamp as the registration claim). Nothing left to claim returns 0.
func (s *LinkOrderService) ClaimGuestOrdersForCustomer(ctx context.Context, customerID string) (int64, error) {
	email, err := s.verifiedCustomerEmail(ctx, customerID)
	if err != nil {
		return 0, err
	}
	if email == "" {
		return 0, apperror.Forbidden("verify your email address before attaching guest orders")
	}
	guestOrders, err := s.orders.FindByContactEmail(ctx, email)
	if err != nil {
		return 0, fmt.Errorf("link order service: find guest orders: %w", err)
	}
	if len(guestOrders) == 0 {
		return 0, nil
	}
	var linked int64
	err = s.persistOrderLink(ctx, func(orders order.OrderRepository, vouchers voucherCustomerLinker) error {
		n, err := orders.LinkToCustomerByContactEmail(ctx, email, customerID, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("link order service: persist links: %w", err)
		}
		linked = n
		if vouchers == nil {
			return nil
		}
		for i := range guestOrders {
			if err := vouchers.LinkCustomer(ctx, guestOrders[i].ID, customerID); err != nil {
				return fmt.Errorf("link order service: link vouchers: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return linked, nil
}

// verifiedCustomerEmail returns the customer's lower-cased email, or "" when
// it is not verified.
func (s *LinkOrderService) verifiedCustomerEmail(ctx context.Context, customerID string) (string, error) {
	if s.customers == nil {
		return "", fmt.Errorf("link order service: customer lookup not configured")
	}
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return "", fmt.Errorf("link order service: customer id must not be empty")
	}
	c, err := s.customers.FindByID(ctx, customerID)
	if err != nil {
		return "", fmt.Errorf("link order service: find customer: %w", err)
	}
	if c == nil {
		return "", apperror.NotFound("customer not found")
	}
	if c.EmailVerifiedAt == nil {
		return "", nil
	}
	return strings.ToLower(strings.TrimSpace(c.Email)), nil
}
