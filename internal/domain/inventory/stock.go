package inventory

import (
	"errors"
	"time"
)

// StockEntry represents the current stock level for a variant.
type StockEntry struct {
	VariantID string
	Quantity  int
	UpdatedAt time.Time
}

// NewStockEntry creates a StockEntry with validation.
func NewStockEntry(variantID string, quantity int) (StockEntry, error) {
	if variantID == "" {
		return StockEntry{}, errors.New("stock: variant id must not be empty")
	}
	if quantity < 0 {
		return StockEntry{}, errors.New("stock: quantity must not be negative")
	}
	return StockEntry{
		VariantID: variantID,
		Quantity:  quantity,
		UpdatedAt: time.Now().UTC(),
	}, nil
}

// IsAvailable returns true if the stock quantity is greater than zero.
func (s StockEntry) IsAvailable() bool {
	return s.Quantity > 0
}

// HasStock returns true if the stock has at least the requested quantity.
// Negative needed values are considered invalid and return false.
func (s StockEntry) HasStock(needed int) bool {
	if needed < 0 {
		return false
	}
	return s.Quantity >= needed
}

// HeldStockSet reports one stock write made by an admin or a stock sync
// (D4). The entered number means units not yet sold; stock.quantity is the
// sellable quantity, so the units held by active reservations at that
// moment are subtracted from it.
type HeldStockSet struct {
	VariantID string
	// Entered is the number the admin or the stock sync gave.
	Entered int
	// Held is the sum of active reservations (expired or not) when the
	// stock row was locked.
	Held int
	// Before is stock.quantity before the write.
	Before int
	// Quantity is stock.quantity after the write: NetOfHolds(Entered, Held).
	Quantity int
}

// BelowHeld reports that fewer units were entered than are held, so 0 was
// stored. The holds stay; their release adds stock back later.
func (s HeldStockSet) BelowHeld() bool { return s.Entered < s.Held }

// NetOfHolds returns the sellable quantity for an entered number of units
// not yet sold while held units are reserved. Never below 0.
func NetOfHolds(entered, held int) int {
	if entered <= held {
		return 0
	}
	return entered - held
}
