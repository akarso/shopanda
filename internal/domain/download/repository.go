package download

import (
	"context"
	"errors"
)

// ErrCountConflict is returned when UpdateCount matches no row because
// download_count is no longer the value the caller loaded (concurrent
// RecordDownload). The in-memory increment must not be treated as saved.
var ErrCountConflict = errors.New("download grant: download_count conflict")

// Repository persists DownloadGrant rows. Transaction binding is not part
// of this port. WithTx is implemented on the postgres adapter only.
type Repository interface {
	// Insert writes a new grant. A duplicate (order_item_id, asset_id) is a
	// conflict (idempotent order.paid issuance maps this to "already issued").
	Insert(ctx context.Context, g *DownloadGrant) error

	// Update persists expiry / limit / customer_id (extend, revoke).
	// Does not write download_count — use UpdateCount / ResetCount so a
	// concurrent RecordDownload is not clobbered.
	Update(ctx context.Context, g *DownloadGrant) error

	// UpdateCount persists DownloadCount only while the row still has
	// expectedCount (the value before RecordDownload) and is still live
	// (expires_at > now). Zero rows is ErrCountConflict.
	UpdateCount(ctx context.Context, id string, newCount, expectedCount int) error

	// ClaimDownload atomically increments download_count by 1 when the row
	// is owned by customerID, still live (expires_at > now), and under
	// limit (download_count < download_limit). Returns the updated grant.
	// Zero matching rows is ErrCountConflict (caller maps expired/exhausted/
	// ownership via FindByID). Used by storefront delivery (PR-1077).
	ClaimDownload(ctx context.Context, id, customerID string) (*DownloadGrant, error)

	// FindByID returns the grant, or (nil, nil) when missing.
	FindByID(ctx context.Context, id string) (*DownloadGrant, error)

	// FindByOrderItemAndAsset returns the grant for that pair, or (nil, nil).
	FindByOrderItemAndAsset(ctx context.Context, orderItemID, assetID string) (*DownloadGrant, error)

	// ListByCustomerID returns grants for customerID, newest first.
	// Always returns a non-nil slice. Callers must reject empty customerID
	// at the application layer (list guests by order item instead).
	ListByCustomerID(ctx context.Context, customerID string) ([]DownloadGrant, error)

	// ListByOrderItemID returns grants for orderItemID, newest first.
	// Always returns a non-nil slice.
	ListByOrderItemID(ctx context.Context, orderItemID string) ([]DownloadGrant, error)

	// CountByAssetID returns how many live grants (expires_at > now)
	// reference the asset (media delete guard). Expired/revoked rows are
	// excluded so they do not pin blobs forever. Always >= 0.
	CountByAssetID(ctx context.Context, assetID string) (int, error)

	// DeleteExpiredOrRevokedByAssetID removes non-live grant rows for the
	// asset so ON DELETE RESTRICT does not block media.Delete after the
	// live-only count check. Returns how many rows were deleted.
	DeleteExpiredOrRevokedByAssetID(ctx context.Context, assetID string) (int, error)
}

// GrantSettingsRow is one override joined to its product slug for CSV export.
type GrantSettingsRow struct {
	ProductID     string
	Slug          string
	ExpiryDays    *int
	DownloadLimit *int
}

// SettingsRepository persists optional per-product grant overrides.
type SettingsRepository interface {
	// FindByProductID returns settings, or (nil, nil) when no override row.
	FindByProductID(ctx context.Context, productID string) (*GrantSettings, error)

	// Upsert inserts or replaces the override row for the product.
	Upsert(ctx context.Context, s *GrantSettings) error

	// Remove deletes the override row. NotFound when missing.
	Remove(ctx context.Context, productID string) error

	// ListDownloadable returns override rows whose product type is downloadable.
	// Draft and archived products are included only when ctx has the operator
	// read scope. Ordered by slug, then product id.
	ListDownloadable(ctx context.Context) ([]GrantSettingsRow, error)
}
