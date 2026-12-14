package returns

import (
	"context"
	"fmt"
	"strings"

	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// FullRefundCredit is the store credit a full refund of an order's payment
// outside returns gives back (PR-2104, FU04).
type FullRefundCredit struct {
	OrderID    string
	CustomerID string
	// Amount is zero (in the order currency) when nothing is owed.
	Amount shared.Money
}

// FullRefundCredit returns the store credit the order used minus what its
// refunded returns already gave back (PR-1929 split). It refuses, before
// any money moves, when credit is owed but store credit is not wired or the
// order has no customer.
func (s *Service) FullRefundCredit(ctx context.Context, orderID string) (FullRefundCredit, error) {
	ord, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return FullRefundCredit{}, fmt.Errorf("returns: find order: %w", err)
	}
	if ord == nil {
		return FullRefundCredit{}, apperror.NotFound("order not found")
	}
	paid, err := newOrderPaidSplit(ord)
	if err != nil {
		return FullRefundCredit{}, err
	}
	list, err := s.returns.FindByOrderID(ctx, ord.ID)
	if err != nil {
		return FullRefundCredit{}, fmt.Errorf("returns: list order returns: %w", err)
	}
	given := int64(0)
	for _, ret := range list {
		if ret.Status() != domainReturns.StatusRefunded {
			continue
		}
		split, err := ret.RefundedSplit()
		if err != nil {
			return FullRefundCredit{}, fmt.Errorf("returns: earlier refund amount: %w", err)
		}
		given += split.StoreCredit
	}
	owed := paid.credit - given
	if owed < 0 {
		owed = 0
	}
	amount, err := shared.NewMoney(owed, paid.grand.Currency())
	if err != nil {
		return FullRefundCredit{}, fmt.Errorf("returns: full refund credit: %w", err)
	}
	if owed > 0 {
		if s.storeCredit == nil {
			return FullRefundCredit{}, fmt.Errorf("returns: store credit of %d owed on full refund but store credit is not wired", owed)
		}
		if strings.TrimSpace(ord.CustomerID) == "" {
			return FullRefundCredit{}, apperror.Validation("order paid with store credit has no customer to give the store credit back to")
		}
	}
	return FullRefundCredit{OrderID: ord.ID, CustomerID: ord.CustomerID, Amount: amount}, nil
}

// RestoreFullRefundCredit gives c.Amount back to the customer with the key
// full-refund:<payment id>, so a retry of the full refund credits once.
// Zero does nothing.
func (s *Service) RestoreFullRefundCredit(ctx context.Context, c FullRefundCredit, paymentID string) error {
	if !c.Amount.IsPositive() {
		return nil
	}
	if s.storeCredit == nil {
		return fmt.Errorf("returns: store credit is not wired")
	}
	note := fmt.Sprintf("full refund of payment %s (order %s)", paymentID, c.OrderID)
	if err := s.storeCredit.Restore(ctx, c.CustomerID, c.Amount, note, fullRefundCreditKey(paymentID)); err != nil {
		s.log.Error("returns.full_refund.store_credit_failed", err, map[string]interface{}{
			"order_id":      c.OrderID,
			"payment_id":    paymentID,
			"credit_amount": c.Amount.Amount(),
		})
		return fmt.Errorf("returns: full refund store credit: %w", err)
	}
	return nil
}

func fullRefundCreditKey(paymentID string) string {
	return "full-refund:" + paymentID
}
