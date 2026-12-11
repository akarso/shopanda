package store

import "context"

// StoreCopier creates a store from an existing store's settings (PR-1986).
type StoreCopier interface {
	// CopySettings inserts target and copies the per-store settings of
	// sourceID to it, all or nothing. Prices, products and tax rates are not
	// copied. Returns a NotFound error when sourceID does not exist.
	CopySettings(ctx context.Context, sourceID string, target *Store) error
}
