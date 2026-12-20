package inventory

import (
	"context"
	"fmt"
)

// MaxStockBatchRows caps one batch stock write: the largest page of the
// admin inventory grid (PR-1972c), 200 since PR-2152.
const MaxStockBatchRows = 200

// StockStatus is the status column of the admin inventory grid.
type StockStatus string

const (
	StockStatusInStock   StockStatus = "in_stock"
	StockStatusLow       StockStatus = "low"
	StockStatusOut       StockStatus = "out"
	StockStatusBackorder StockStatus = "backorder"
	// StockStatusUntracked: the product's stock is not counted (PR-1982b).
	StockStatusUntracked StockStatus = "untracked"
)

// StatusOf names a row's status from its available quantity: below 0 is
// backorder (units owed), 0 is out, 1 to lowThreshold-1 is low, the rest is
// in stock.
func StatusOf(available, lowThreshold int) StockStatus {
	switch {
	case available < 0:
		return StockStatusBackorder
	case available == 0:
		return StockStatusOut
	case available < lowThreshold:
		return StockStatusLow
	default:
		return StockStatusInStock
	}
}

// ParseStockStatus accepts a status name; "" means no status filter.
func ParseStockStatus(s string) (StockStatus, error) {
	switch StockStatus(s) {
	case "", StockStatusInStock, StockStatusLow, StockStatusOut, StockStatusBackorder, StockStatusUntracked:
		return StockStatus(s), nil
	}
	return "", fmt.Errorf("status must be one of in_stock, low, out, backorder, untracked")
}

// InventorySort is a sortable column of the admin inventory grid.
type InventorySort string

const (
	SortSKU       InventorySort = "sku"
	SortProduct   InventorySort = "product"
	SortVariant   InventorySort = "variant"
	SortOnHand    InventorySort = "on_hand"
	SortReserved  InventorySort = "reserved"
	SortAvailable InventorySort = "available"
	SortStatus    InventorySort = "status"
)

// ParseInventorySort reads "column" or "-column" (descending); "" is SKU
// ascending.
func ParseInventorySort(s string) (InventorySort, bool, error) {
	desc := len(s) > 0 && s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch InventorySort(s) {
	case "":
		if desc {
			break
		}
		return SortSKU, false, nil
	case SortSKU, SortProduct, SortVariant, SortOnHand, SortReserved, SortAvailable, SortStatus:
		return InventorySort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be one of sku, product, variant, on_hand, reserved, available, status (prefix - for descending)")
}

// InventoryGridFilter selects one page of the admin inventory grid
// (PR-1972c). Search matches SKU, product or variant name; SKU the SKU;
// Product the product or variant name (case-insensitive substrings, empty =
// no filter). Status keeps one status, judged with LowThreshold; a variant
// whose stock is not tracked (PR-1982b) has only the untracked status. Rows
// are ordered by Sort (Desc reverses it), then by variant id. Status sorts
// by urgency: backorder, out, low, in stock, untracked.
type InventoryGridFilter struct {
	Search       string
	SKU          string
	Product      string
	Status       StockStatus
	LowThreshold int
	Sort         InventorySort
	Desc         bool
	Offset       int
	Limit        int
}

// InventoryGridReader lists the admin inventory grid and counts the rows the
// same filter matches.
type InventoryGridReader interface {
	ListInventoryGrid(ctx context.Context, filter InventoryGridFilter) ([]InventoryListItem, error)
	CountInventoryGrid(ctx context.Context, filter InventoryGridFilter) (int, error)
}

// StockBatchRow is one variant's new on-hand number (units not yet sold,
// as the admin enters it) and the on-hand number the page showed.
type StockBatchRow struct {
	VariantID      string
	OnHand         int
	ExpectedOnHand int
}

// StockBatchWritten is one stock row a batch wrote.
type StockBatchWritten struct {
	ProductID string
	SKU       string
	Set       HeldStockSet
}

// StockBatchRowError names a row a batch refused. CurrentOnHand is set when
// the row's stock changed since the page was loaded (a conflict).
type StockBatchRowError struct {
	VariantID     string
	Message       string
	CurrentOnHand *int
}

// StockBatchRefusedError is returned when one or more rows cannot be
// written. Nothing was written.
type StockBatchRefusedError struct {
	Rows []StockBatchRowError
}

func (e *StockBatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 stock change could not be saved; nothing was saved"
	}
	return fmt.Sprintf("%d stock changes could not be saved; nothing was saved", len(e.Rows))
}

// Conflict reports whether any refused row changed since the page loaded.
func (e *StockBatchRefusedError) Conflict() bool {
	for _, r := range e.Rows {
		if r.CurrentOnHand != nil {
			return true
		}
	}
	return false
}

// StockBatchWriter writes on-hand numbers in one transaction, all or nothing
// (PR-1972c). Like the single admin adjust it locks each product row,
// refuses dynamic-stock bundles and subtracts held units (SetStocksNetOfHolds).
// A row whose on hand (stock plus held units, under the lock) is not its
// ExpectedOnHand is refused as a conflict, so a stale page never overwrites
// sales. Unknown variants, refused products and conflicts return
// *StockBatchRefusedError naming every such row.
type StockBatchWriter interface {
	WriteStockBatch(ctx context.Context, rows []StockBatchRow) ([]StockBatchWritten, error)
}
