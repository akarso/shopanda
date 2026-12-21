package media

import "context"

// ListFilter narrows and pages an asset list.
type ListFilter struct {
	// Search matches part of the filename, ignoring case. Empty = all.
	Search string
	// Type keeps one group of files (PR-1918f3). Empty = all.
	Type TypeGroup
	// Sort orders the rows, then id in the same direction; Desc reverses
	// it. Empty Sort = newest first (Desc is then ignored).
	Sort   GridSort
	Desc   bool
	Offset int
	Limit  int
}

// AssetCounter counts the assets a filter matches (paging ignored), for
// the media library grid (PR-1918f3).
type AssetCounter interface {
	Count(ctx context.Context, f ListFilter) (int, error)
}

// AssetRepository defines persistence operations for assets.
type AssetRepository interface {
	// Save persists a new asset.
	Save(ctx context.Context, a *Asset) error

	// FindByID returns an asset by its ID.
	// Returns (nil, nil) when the asset does not exist.
	FindByID(ctx context.Context, id string) (*Asset, error)

	// List returns a page of assets, newest first, optionally narrowed by
	// a filename search.
	List(ctx context.Context, f ListFilter) ([]Asset, error)

	// Delete removes an asset record by ID.
	Delete(ctx context.Context, id string) error
}
