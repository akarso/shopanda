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
}

// Available returns the sellable quantity: units not yet sold minus held
// units. It is negative when units are owed on backorder (PR-1982).
func (i InventoryListItem) Available() int {
	return i.Quantity - i.Reserved
}
