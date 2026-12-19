package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxAssetListLimit = maxGridLimit

// Compile-time check.
var _ media.AssetCounter = (*AssetRepo)(nil)

var _ media.AssetRepository = (*AssetRepo)(nil)

// AssetRepo implements media.AssetRepository using PostgreSQL.
type AssetRepo struct {
	db *sql.DB
	tx *sql.Tx
}

// assetQueryer is the subset of *sql.DB and *sql.Tx used by this repo.
type assetQueryer interface {
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

// NewAssetRepo returns a new AssetRepo backed by db.
func NewAssetRepo(db *sql.DB) (*AssetRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewAssetRepo: nil *sql.DB")
	}
	return &AssetRepo{db: db}, nil
}

// WithTx returns a repo bound to the given transaction.
func (r *AssetRepo) WithTx(tx *sql.Tx) media.AssetRepository {
	return &AssetRepo{db: r.db, tx: tx}
}

func (r *AssetRepo) queryer() assetQueryer {
	if r.tx != nil {
		return r.tx
	}
	return r.db
}

// LockForUpdate locks the asset row (SELECT FOR UPDATE) and returns the locked
// row, or NotFound when missing. The repo must be bound to a transaction via
// WithTx (same as ProductRepo.LockForUpdate). Used by DownloadableFileService.Attach
// in the same transaction as the downloadable_files upsert (PR-1074/PR-1077).
func (r *AssetRepo) LockForUpdate(ctx context.Context, id string) (*media.Asset, error) {
	if r.tx == nil {
		return nil, fmt.Errorf("asset_repo: lock for update: transaction required")
	}
	if id == "" {
		return nil, apperror.Validation("asset id must not be empty")
	}
	const q = `SELECT id, path, filename, mime_type, size, meta, thumbnails, created_at
		FROM assets WHERE id = $1 FOR UPDATE`
	a, err := r.scanAsset(r.tx.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperror.NotFound("asset not found")
	}
	if err != nil {
		return nil, fmt.Errorf("asset_repo: lock for update: %w", err)
	}
	return a, nil
}

// Save persists a new asset.
func (r *AssetRepo) Save(ctx context.Context, a *media.Asset) error {
	metaJSON, err := json.Marshal(a.Meta)
	if err != nil {
		return fmt.Errorf("asset_repo: marshal meta: %w", err)
	}
	thumbJSON, err := json.Marshal(a.Thumbnails)
	if err != nil {
		return fmt.Errorf("asset_repo: marshal thumbnails: %w", err)
	}

	const q = `INSERT INTO assets (id, path, filename, mime_type, size, meta, thumbnails, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

	_, err = r.queryer().ExecContext(ctx, q,
		a.ID, a.Path, a.Filename, a.MimeType, a.Size, metaJSON, thumbJSON, a.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("asset_repo: save: %w", err)
	}
	return nil
}

// FindByID returns an asset by its ID.
// Returns (nil, nil) when the asset does not exist.
func (r *AssetRepo) FindByID(ctx context.Context, id string) (*media.Asset, error) {
	const q = `SELECT id, path, filename, mime_type, size, meta, thumbnails, created_at
		FROM assets WHERE id = $1`

	a, err := r.scanAsset(r.queryer().QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("asset_repo: find by id: %w", err)
	}
	return a, nil
}

// FindByPath returns the asset stored at path (exact match), or nil. Product
// CSV import uses it to match image URLs to the media library (PR-2131).
func (r *AssetRepo) FindByPath(ctx context.Context, path string) (*media.Asset, error) {
	if path == "" {
		return nil, nil
	}
	const q = `SELECT id, path, filename, mime_type, size, meta, thumbnails, created_at
		FROM assets WHERE path = $1 ORDER BY created_at, id LIMIT 1`
	a, err := r.scanAsset(r.queryer().QueryRowContext(ctx, q, path))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("asset_repo: find by path: %w", err)
	}
	return a, nil
}

// FindByIDs returns the assets with the given ids, in no fixed order.
// Missing ids are left out; an empty list does not query (PR-1991).
func (r *AssetRepo) FindByIDs(ctx context.Context, ids []string) ([]media.Asset, error) {
	if len(ids) == 0 {
		return []media.Asset{}, nil
	}
	const q = `SELECT id, path, filename, mime_type, size, meta, thumbnails, created_at
		FROM assets WHERE id = ANY($1)`
	rows, err := r.queryer().QueryContext(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("asset_repo: find by ids: %w", err)
	}
	defer rows.Close()
	assets := make([]media.Asset, 0, len(ids))
	for rows.Next() {
		a, scanErr := r.scanAsset(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("asset_repo: find by ids scan: %w", scanErr)
		}
		assets = append(assets, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("asset_repo: find by ids rows: %w", err)
	}
	return assets, nil
}

// assetListWhere is the filter clause of List and Count. Search matches
// part of the filename, ignoring case; LIKE wildcards in it match
// literally. Type keeps a group of mime types (PR-1918f3).
func assetListWhere(f media.ListFilter, args *gridArgs) string {
	var where []string
	if f.Search != "" {
		where = append(where, `filename ILIKE `+args.add("%"+escapeLike(f.Search)+"%")+` ESCAPE '\'`)
	}
	switch f.Type {
	case media.TypeImage:
		where = append(where, `mime_type LIKE 'image/%'`)
	case media.TypePDF:
		where = append(where, `mime_type = 'application/pdf'`)
	case media.TypeZIP:
		where = append(where, `mime_type = 'application/zip'`)
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// assetListOrder is the ORDER BY list; ties by id in the same direction.
// No Sort is the newest first.
func assetListOrder(f media.ListFilter) string {
	if f.Sort == "" {
		return "created_at DESC, id DESC"
	}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	col := "created_at"
	switch f.Sort {
	case media.SortFilename:
		col = "lower(filename)"
	case media.SortSize:
		col = "size"
	}
	return col + dir + ", id" + dir
}

// List returns a page of assets, newest first unless f.Sort says
// otherwise, narrowed by the filename search and type.
func (r *AssetRepo) List(ctx context.Context, f media.ListFilter) ([]media.Asset, error) {
	limit, offset := f.Limit, f.Offset
	if limit <= 0 {
		limit = 20
	}
	if limit > maxAssetListLimit {
		limit = maxAssetListLimit
	}
	if offset < 0 {
		offset = 0
	}

	args := &gridArgs{}
	q := `SELECT id, path, filename, mime_type, size, meta, thumbnails, created_at
		FROM assets` + assetListWhere(f, args) + ` ORDER BY ` + assetListOrder(f) +
		` LIMIT ` + args.add(limit) + ` OFFSET ` + args.add(offset)
	rows, err := r.queryer().QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("asset_repo: list: %w", err)
	}
	defer rows.Close()

	assets := make([]media.Asset, 0)
	for rows.Next() {
		a, scanErr := r.scanAsset(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("asset_repo: list scan: %w", scanErr)
		}
		assets = append(assets, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("asset_repo: list rows: %w", err)
	}
	return assets, nil
}

// Count counts the assets the filter matches, paging ignored (PR-1918f3).
func (r *AssetRepo) Count(ctx context.Context, f media.ListFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.queryer().QueryRowContext(ctx, `SELECT COUNT(*) FROM assets`+assetListWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("asset_repo: count: %w", err)
	}
	return n, nil
}

// Delete removes an asset record by ID.
func (r *AssetRepo) Delete(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("asset_repo: delete: empty id")
	}
	const q = `DELETE FROM assets WHERE id = $1`
	res, err := r.queryer().ExecContext(ctx, q, id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			// Safety net when a join still references the asset
			// (downloadable_files or download_grants ON DELETE RESTRICT).
			// media.Service.Delete counts both before the row delete; this
			// mapping covers a concurrent attach/grant after the counts.
			if strings.Contains(pgErr.ConstraintName, "download_grants") {
				return apperror.Validation("asset is referenced by a download grant")
			}
			if strings.Contains(pgErr.ConstraintName, "product_documents") {
				// A product listed it after media delete checked (PR-1962c2).
				return apperror.Validation("asset is listed as a product document")
			}
			return apperror.Validation("asset is still attached to a downloadable product")
		}
		return fmt.Errorf("asset_repo: delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("asset_repo: delete rows affected: %w", err)
	}
	if n == 0 {
		return apperror.NotFound("asset not found")
	}
	return nil
}

func (r *AssetRepo) scanAsset(scanner interface {
	Scan(dest ...interface{}) error
}) (*media.Asset, error) {
	var a media.Asset
	var metaJSON, thumbJSON []byte
	err := scanner.Scan(&a.ID, &a.Path, &a.Filename, &a.MimeType, &a.Size, &metaJSON, &thumbJSON, &a.CreatedAt)
	if err != nil {
		return nil, err
	}
	if len(metaJSON) > 0 {
		if err := json.Unmarshal(metaJSON, &a.Meta); err != nil {
			return nil, fmt.Errorf("asset_repo: unmarshal meta: %w", err)
		}
	}
	if a.Meta == nil {
		a.Meta = make(map[string]interface{})
	}
	a.Thumbnails = make(map[string]string)
	if len(thumbJSON) > 0 {
		if err := json.Unmarshal(thumbJSON, &a.Thumbnails); err != nil {
			return nil, fmt.Errorf("asset_repo: unmarshal thumbnails: %w", err)
		}
	}
	return &a, nil
}
