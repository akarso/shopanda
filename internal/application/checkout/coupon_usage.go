package checkout

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// CouponNoLongerAvailableMessage is returned when the cart's coupon is used
// up, inactive or deleted at the moment the order is created (PR-1912).
const CouponNoLongerAvailableMessage = "coupon is no longer available"

// couponUsageBinder binds coupon use counting to the order-save transaction.
type couponUsageBinder interface {
	UsageWithTx(tx *sql.Tx) promotion.CouponUsageRepository
}

// WithCouponUsage counts one use of the cart's coupon in the transaction that
// saves the order (PR-1912). When the coupon is used up the order is not
// saved and checkout fails with CouponNoLongerAvailableMessage. db is the
// same handle WithAssignmentFlow takes; a nil db keeps the one already set.
// A cart with a coupon fails closed when no transaction is available.
func (s *CreateOrderStep) WithCouponUsage(usage couponUsageBinder, db assignmentTxBeginner) *CreateOrderStep {
	if s == nil {
		return nil
	}
	s.coupons = usage
	if db != nil {
		s.tx = db
	}
	return s
}

// couponToConsume returns the cart's coupon code when usage counting is on.
func (s *CreateOrderStep) couponToConsume(cctx *Context) string {
	if s == nil || s.coupons == nil || cctx == nil || cctx.Cart == nil {
		return ""
	}
	return promotion.NormalizeCouponCode(cctx.Cart.CouponCode)
}

// consumeCoupon counts one use of code inside tx and records it on o.
func (s *CreateOrderStep) consumeCoupon(ctx context.Context, tx *sql.Tx, o *order.Order, code string) error {
	ok, err := s.coupons.UsageWithTx(tx).ConsumeUse(ctx, code)
	if err != nil {
		return fmt.Errorf("create_order: coupon %s: %w", code, err)
	}
	if !ok {
		return apperror.Wrap(apperror.CodeConflict, CouponNoLongerAvailableMessage,
			fmt.Errorf("create_order: coupon %s is used up, inactive or deleted", code))
	}
	o.CouponCode = code
	return nil
}

// CouponUseReleaser gives back the coupon use of an order that failed
// (order.failed from checkout compensation or payment failure). Release is
// idempotent in the repository, so a repeated order.failed releases once.
type CouponUseReleaser struct {
	usage promotion.CouponUsageRepository
	log   logger.Logger
}

// NewCouponUseReleaser creates a CouponUseReleaser.
func NewCouponUseReleaser(usage promotion.CouponUsageRepository, log logger.Logger) *CouponUseReleaser {
	if usage == nil {
		panic("checkout.NewCouponUseReleaser: nil coupon usage")
	}
	if log == nil {
		panic("checkout.NewCouponUseReleaser: nil logger")
	}
	return &CouponUseReleaser{usage: usage, log: log}
}

// HandleOrderFailed releases the failed order's coupon use, if any.
func (h *CouponUseReleaser) HandleOrderFailed(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(order.OrderStatusChangedData)
	if !ok {
		return fmt.Errorf("checkout: %s: unexpected event data type %T", evt.Name, evt.Data)
	}
	orderID := strings.TrimSpace(data.OrderID)
	if orderID == "" {
		return fmt.Errorf("checkout: %s: missing order id", evt.Name)
	}
	released, err := h.usage.ReleaseOrderUse(ctx, orderID)
	if err != nil {
		return fmt.Errorf("checkout: release coupon use for order %s: %w", orderID, err)
	}
	if released {
		h.log.Info("checkout.coupon_use.released", map[string]interface{}{
			"order_id": orderID,
		})
	}
	return nil
}
