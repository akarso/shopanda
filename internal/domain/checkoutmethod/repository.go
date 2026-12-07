package checkoutmethod

import "context"

type Repository interface {
	// List returns all scopes ordered by code, then store ID with global first.
	List(ctx context.Context, kind Kind) ([]Settings, error)
	// Get returns nil, nil for a missing row. An empty store ID selects the global row.
	Get(ctx context.Context, kind Kind, code, storeID string) (*Settings, error)
	// Upsert normalizes settings and replaces the row.
	Upsert(ctx context.Context, settings Settings) error
	// Delete succeeds even if the row is already absent.
	Delete(ctx context.Context, kind Kind, code, storeID string) error
}
