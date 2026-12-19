package pricing

import (
	"context"
	"fmt"
)

// MaxPriceBatchRows caps one batch price write: the largest page of the
// admin price grid (PR-1972b), 200 since PR-2152.
const MaxPriceBatchRows = 200

// PriceGridFilter selects one page of the admin price grid (PR-1972b).
// Currency and StoreID are the scope; StoreID "" is the global price. SKU
// matches the variant SKU, Product the product or variant name: both are
// case-insensitive substrings, empty = no filter.
type PriceGridFilter struct {
	Currency string
	StoreID  string
	SKU      string
	Product  string
	Offset   int
	Limit    int
}

// PriceGridRow is one variant with its price in the scope. Amount is the
// scope's own price row (nil when there is none). GlobalFallback is the
// global price, set only when the scope is a store without its own row.
type PriceGridRow struct {
	VariantID      string
	ProductID      string
	SKU            string
	ProductName    string
	VariantName    string
	Amount         *int64
	GlobalFallback *int64
}

// PriceGridReader lists the admin price grid with one query per page,
// ordered by SKU, and counts the variants the same filter matches.
type PriceGridReader interface {
	ListPriceGrid(ctx context.Context, filter PriceGridFilter) ([]PriceGridRow, error)
	CountPriceGrid(ctx context.Context, filter PriceGridFilter) (int, error)
}

// PriceBatchRow is one variant's new amount in minor units.
type PriceBatchRow struct {
	VariantID string
	Amount    int64
}

// WrittenPrice is one price row a batch wrote.
type WrittenPrice struct {
	PriceID   string
	VariantID string
	ProductID string
	Amount    int64
}

// PriceBatchRowError names a row a batch refused and why.
type PriceBatchRowError struct {
	VariantID string
	Message   string
}

// PriceBatchRefusedError is returned when one or more rows of a batch
// cannot be written. Nothing was written.
type PriceBatchRefusedError struct {
	Rows []PriceBatchRowError
}

func (e *PriceBatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 price could not be saved; nothing was saved"
	}
	return fmt.Sprintf("%d prices could not be saved; nothing was saved", len(e.Rows))
}

// PriceBatchWriter writes amounts for one store and currency in one
// transaction, all or nothing (PR-1972b). Like the single price save it
// locks each product row, refuses grouped products and dynamic-priced
// bundles, and records a price history snapshot per row. A variant that
// does not exist, or a refused product, returns *PriceBatchRefusedError
// naming every such row.
type PriceBatchWriter interface {
	WritePriceBatch(ctx context.Context, storeID, currency string, rows []PriceBatchRow) ([]WrittenPrice, error)
}
