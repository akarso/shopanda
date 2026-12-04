package inventory

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/event"
)

// OrderReservationHandler settles an order's reservations on order events
// (PR-1904): order.paid confirms them (stock stays deducted), order.failed
// releases them and restores stock. Both are idempotent: the repository only
// changes reservations that are still active.
type OrderReservationHandler struct {
	reservations inventory.OrderReservationRepository
	log          Logger

	// variants and bus are set together by SetEventPublishing.
	variants catalog.VariantRepository
	bus      *event.Bus
}

// NewOrderReservationHandler creates an OrderReservationHandler.
func NewOrderReservationHandler(reservations inventory.OrderReservationRepository, log Logger) *OrderReservationHandler {
	if reservations == nil {
		panic("inventory.NewOrderReservationHandler: nil reservations")
	}
	if log == nil {
		panic("inventory.NewOrderReservationHandler: nil logger")
	}
	return &OrderReservationHandler{reservations: reservations, log: log}
}

// SetEventPublishing publishes inventory.EventStockUpdated for every
// reservation released on order.failed, like the expiry sweep. Left unset,
// nothing is published.
func (h *OrderReservationHandler) SetEventPublishing(variants catalog.VariantRepository, bus *event.Bus) {
	h.variants = variants
	h.bus = bus
}

// HandleOrderPaid confirms the paid order's active reservations.
func (h *OrderReservationHandler) HandleOrderPaid(ctx context.Context, evt event.Event) error {
	orderID, err := orderIDFromEvent(evt)
	if err != nil {
		return err
	}
	confirmed, err := h.reservations.ConfirmForOrder(ctx, orderID)
	if err != nil {
		return fmt.Errorf("inventory: confirm reservations for order %s: %w", orderID, err)
	}
	h.log.Info("inventory.order_reservations.confirmed", map[string]interface{}{
		"order_id":  orderID,
		"confirmed": confirmed,
	})
	return nil
}

// HandleOrderFailed releases the failed order's active reservations,
// restores stock, and publishes inventory.EventStockUpdated per release.
func (h *OrderReservationHandler) HandleOrderFailed(ctx context.Context, evt event.Event) error {
	orderID, err := orderIDFromEvent(evt)
	if err != nil {
		return err
	}
	released, err := h.reservations.ReleaseForOrder(ctx, orderID)
	if err != nil {
		return fmt.Errorf("inventory: release reservations for order %s: %w", orderID, err)
	}
	for _, rr := range released {
		publishStockRestored(ctx, h.variants, h.bus, "inventory.order_failed", rr.VariantID, rr.Quantity)
	}
	h.log.Info("inventory.order_reservations.released", map[string]interface{}{
		"order_id": orderID,
		"released": len(released),
	})
	return nil
}

func orderIDFromEvent(evt event.Event) (string, error) {
	data, ok := evt.Data.(order.OrderStatusChangedData)
	if !ok {
		return "", fmt.Errorf("inventory: %s: unexpected event data type %T", evt.Name, evt.Data)
	}
	orderID := strings.TrimSpace(data.OrderID)
	if orderID == "" {
		return "", fmt.Errorf("inventory: %s: missing order id", evt.Name)
	}
	return orderID, nil
}
