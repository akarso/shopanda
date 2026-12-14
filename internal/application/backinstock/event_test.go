package backinstock_test

import (
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/event"
)

func inventoryEvent(productID string) event.Event {
	return event.New(inventory.EventStockUpdated, "test", inventory.StockUpdatedData{ProductID: productID})
}
