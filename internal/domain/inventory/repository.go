package inventory

import "context"

// StockRepository defines persistence operations for inventory stock.
type StockRepository interface {
	// GetStock returns the stock entry for a variant.
	// Returns a zero-quantity entry (not an error) when no stock record exists.
	GetStock(ctx context.Context, variantID string) (StockEntry, error)

	// SetStock sets the absolute stock quantity for a variant.
	// Creates the record if it does not exist, updates it otherwise.
	SetStock(ctx context.Context, entry *StockEntry) error

	// ListStock returns a page of stock entries ordered by variant_id.
	// offset must be >= 0; limit must be > 0.
	ListStock(ctx context.Context, offset, limit int) ([]StockEntry, error)

	// ListInventory returns a paginated admin inventory view for all variants.
	// search filters by SKU, variant name, or product name (case-insensitive).
	ListInventory(ctx context.Context, offset, limit int, search string) ([]InventoryListItem, error)

	// GetInventoryItem returns the admin inventory view for a single variant.
	GetInventoryItem(ctx context.Context, variantID string) (InventoryListItem, error)
}

// HeldStockWriter sets stock from a number of units not yet sold (D4): it
// locks each stock row (creating a missing one), reads the units held by
// active reservations, and stores max(0, entered - held). The Postgres
// repository implements it on a repo bound to a transaction (WithTx), so
// the write commits with the caller's other row locks.
type HeldStockWriter interface {
	SetStocksNetOfHolds(ctx context.Context, entries []StockEntry) ([]HeldStockSet, error)
}

// HeldStockReader reads the units held by active reservations, expired or
// not, per variant: the same sum the admin inventory list adds to stock
// (D4). A variant without holds is absent from the map.
type HeldStockReader interface {
	HeldByVariantIDs(ctx context.Context, variantIDs []string) (map[string]int, error)
}
