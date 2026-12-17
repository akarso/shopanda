package inventory

import "time"

// InventoryListItem is an admin inventory row enriched with catalog labels.
// Quantity is the units not yet sold (the number an admin enters: stock
// plus held units), Reserved the units in active reservations, and
// Available the sellable stock (D4).
type InventoryListItem struct {
	VariantID   string
	ProductID   string
	SKU         string
	ProductName string
	VariantName string
	Quantity    int
	Reserved    int
	UpdatedAt   time.Time
	// Untracked: the product's stock is not counted (PR-1982b). Set by the
	// inventory grid only.
	Untracked bool
}

// Status is the grid status: untracked, else StatusOf the available
// quantity.
func (i InventoryListItem) Status(lowThreshold int) StockStatus {
	if i.Untracked {
		return StockStatusUntracked
	}
	return StatusOf(i.Available(), lowThreshold)
}

// Available returns the sellable quantity: units not yet sold minus held
// units. It is negative when units are owed on backorder (PR-1982).
func (i InventoryListItem) Available() int {
	return i.Quantity - i.Reserved
}
