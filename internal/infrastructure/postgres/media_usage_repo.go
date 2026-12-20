package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/media"
)

// MediaUsageRepo finds where a media file is used as a store logo or
// favicon, as a hero block image (PR-1918f3), or as a product document
// (PR-1962c2). Media delete refuses such a file.
type MediaUsageRepo struct {
	db *sql.DB
}

// NewMediaUsageRepo returns a MediaUsageRepo backed by db.
func NewMediaUsageRepo(db *sql.DB) (*MediaUsageRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewMediaUsageRepo: nil *sql.DB")
	}
	return &MediaUsageRepo{db: db}, nil
}

// ListAssetUses returns up to limit uses of the asset: store logos and
// favicons by media id, hero blocks by image_asset_id or, when url is not
// empty, by image_url; products whose documents list it, named
// "Name (slug)". Ordered by kind, then name.
func (r *MediaUsageRepo) ListAssetUses(ctx context.Context, assetID, url string, limit int) ([]media.AssetUse, error) {
	if assetID == "" || limit <= 0 {
		return nil, nil
	}
	const q = `SELECT kind, name FROM (
			SELECT 1 AS ord, 'store_logo' AS kind, s.name AS name FROM store_site_identities i JOIN stores s ON s.id = i.store_id WHERE i.logo_media_id = $1
			UNION ALL
			SELECT 2, 'store_favicon', s.name FROM store_site_identities i JOIN stores s ON s.id = i.store_id WHERE i.favicon_media_id = $1
			UNION ALL
			SELECT 3, 'hero_block', b.title FROM content_blocks b
			WHERE b.block_type = 'hero' AND (b.config->>'image_asset_id' = $1 OR ($2 <> '' AND b.config->>'image_url' = $2))
			UNION ALL
			SELECT 4, 'product_document', p.name || ' (' || p.slug || ')' FROM product_documents d JOIN products p ON p.id = d.product_id WHERE d.asset_id = $1
		) u ORDER BY ord, name LIMIT $3`
	rows, err := r.db.QueryContext(ctx, q, assetID, url, limit)
	if err != nil {
		return nil, fmt.Errorf("media_usage_repo: list: %w", err)
	}
	defer rows.Close()
	var out []media.AssetUse
	for rows.Next() {
		var u media.AssetUse
		if err := rows.Scan(&u.Kind, &u.Name); err != nil {
			return nil, fmt.Errorf("media_usage_repo: scan: %w", err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("media_usage_repo: rows: %w", err)
	}
	return out, nil
}
