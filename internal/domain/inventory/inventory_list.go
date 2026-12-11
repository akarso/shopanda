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

// Available returns the sellable quantity: units not yet sold minus held units.
func (i InventoryListItem) Available() int {
	available := i.Quantity - i.Reserved
	if available < 0 {
		return 0
	}
	return available
}
