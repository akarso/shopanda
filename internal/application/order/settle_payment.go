package order

import (
	"context"
	"fmt"
	"strings"

	domainOrder "github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// settleOrderReader is the order read used by PaymentSettler.
type settleOrderReader interface {
	FindByID(ctx context.Context, id string) (*domainOrder.Order, error)
}

// PaymentSettler marks an order paid when its money settles (sync checkout
// payment, $0 checkout, payment webhooks) and publishes order.paid.
// Admin and integration status changes keep using StatusService.
type PaymentSettler struct {
	orders   settleOrderReader
	statuses domainOrder.ConditionalStatusWriter
	bus      paidEventBus
	log      logger.Logger
}

// NewPaymentSettler returns a PaymentSettler. bus may be nil (no publish).
func NewPaymentSettler(
	orders settleOrderReader,
	statuses domainOrder.ConditionalStatusWriter,
	bus paidEventBus,
	log logger.Logger,
) *PaymentSettler {
	if orders == nil {
		panic("order: payment settler order reader must not be nil")
	}
	if statuses == nil {
		panic("order: payment settler status writer must not be nil")
	}
	if log == nil {
		panic("order: payment settler logger must not be nil")
	}
	return &PaymentSettler{orders: orders, statuses: statuses, bus: bus, log: log}
}

// Settle moves a pending or confirmed order to paid (compare-and-set on the
// loaded status; one reload when another writer won) and publishes
// order.paid with the real previous status. An already paid order gets
// order.paid again (heal; handlers are idempotent). A failed or cancelled
// order is not changed: no event, error-level log, nil error. A missing
// order is logged and skipped the same way.
//
// Only load/persist errors are returned. Publish errors are logged, since
// the status is already committed and a retry republishes.
// Returns the latest order read (nil when not found).
func (s *PaymentSettler) Settle(ctx context.Context, source, orderID, paymentID string) (*domainOrder.Order, error) {
	res, err := s.SettleDetailed(ctx, source, orderID, paymentID)
	return res.Order, err
}

// SettleResult is Settle's order plus the status the order had when the money
// landed (before this call changed it). Previous is empty when there is no order.
type SettleResult struct {
	Order    *domainOrder.Order
	Previous domainOrder.OrderStatus
}

// SettleDetailed is Settle that also reports the status before the settle, so a
// caller can tell money that paid the order from money that landed on an order that
// was already paid (another payment) or is no longer payable. Only the plugin
// payments port uses the extra fact; webhook behaviour must not depend on it.
func (s *PaymentSettler) SettleDetailed(ctx context.Context, source, orderID, paymentID string) (SettleResult, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return SettleResult{}, fmt.Errorf("order: settle payment: order id must not be empty")
	}
	const attempts = 2
	for attempt := 1; ; attempt++ {
		o, err := s.orders.FindByID(ctx, orderID)
		if err != nil {
			return SettleResult{}, fmt.Errorf("order: settle payment: load order: %w", err)
		}
		if o == nil {
			s.log.Error("order.settle_payment.order_not_found", nil, s.logFields(source, orderID, paymentID, ""))
			return SettleResult{}, nil
		}
		previous := o.Status()
		switch previous {
		case domainOrder.OrderStatusPaid:
			s.publish(ctx, source, o.ID, paymentID, previous)
			return SettleResult{Order: o, Previous: previous}, nil
		case domainOrder.OrderStatusPending, domainOrder.OrderStatusConfirmed:
			// handled below
		default:
			// Money settled on an order that is no longer payable. The
			// refund / reopen decision is PR-1920; do not change it here.
			s.log.Error("order.settle_payment.order_not_payable", nil, s.logFields(source, orderID, paymentID, previous))
			return SettleResult{Order: o, Previous: previous}, nil
		}
		if err := o.SettlePayment(); err != nil {
			return SettleResult{}, fmt.Errorf("order: settle payment: %w", err)
		}
		applied, err := s.statuses.UpdateStatusIf(ctx, o, previous)
		if err != nil {
			return SettleResult{}, fmt.Errorf("order: settle payment: persist: %w", err)
		}
		if applied {
			s.publish(ctx, source, o.ID, paymentID, previous)
			return SettleResult{Order: o, Previous: previous}, nil
		}
		if attempt >= attempts {
			return SettleResult{}, fmt.Errorf("order: settle payment: order %s status changed concurrently", orderID)
		}
	}
}

func (s *PaymentSettler) publish(ctx context.Context, source, orderID, paymentID string, previous domainOrder.OrderStatus) {
	if err := PublishPaid(ctx, s.bus, source, orderID, string(previous), string(domainOrder.OrderStatusPaid)); err != nil {
		s.log.Error("order.settle_payment.publish_failed", err, s.logFields(source, orderID, paymentID, previous))
	}
}

func (s *PaymentSettler) logFields(source, orderID, paymentID string, status domainOrder.OrderStatus) map[string]interface{} {
	fields := map[string]interface{}{
		"order_id": orderID,
		"source":   source,
	}
	if paymentID != "" {
		fields["payment_id"] = paymentID
	}
	if status != "" {
		fields["status"] = string(status)
	}
	return fields
}
