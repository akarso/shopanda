package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/id"
)

var _ inventory.ProductStockSettingsRepository = (*ProductStockSettingsRepo)(nil)

// ProductStockSettingsRepo stores product stock rules in
// product_stock_settings (PR-1982).
type ProductStockSettingsRepo struct {
	db *sql.DB
}

// NewProductStockSettingsRepo returns a repo backed by db.
func NewProductStockSettingsRepo(db *sql.DB) (*ProductStockSettingsRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewProductStockSettingsRepo: nil *sql.DB")
	}
	return &ProductStockSettingsRepo{db: db}, nil
}

const productStockSettingsColumns = `product_id, COALESCE(backorders, ''), backorder_limit, COALESCE(zero_stock_display, ''), COALESCE(back_in_stock, ''), COALESCE(track_stock, '')`

// GetProductStockSettings returns stored rules or the zero settings.
func (r *ProductStockSettingsRepo) GetProductStockSettings(ctx context.Context, productID string) (inventory.ProductStockSettings, error) {
	out := inventory.ProductStockSettings{ProductID: productID}
	if !id.IsUUID(productID) {
		return out, nil
	}
	row := r.db.QueryRowContext(ctx, `SELECT `+productStockSettingsColumns+`
		FROM product_stock_settings WHERE product_id = $1`, productID)
	s, err := scanProductStockSettings(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("product_stock_settings: get: %w", err)
	}
	return s, nil
}

// ListProductStockSettings returns stored rules by product id.
func (r *ProductStockSettingsRepo) ListProductStockSettings(ctx context.Context, productIDs []string) (map[string]inventory.ProductStockSettings, error) {
	ids := make([]string, 0, len(productIDs))
	seen := make(map[string]struct{}, len(productIDs))
	for _, pid := range productIDs {
		if !id.IsUUID(pid) {
			continue
		}
		if _, ok := seen[pid]; ok {
			continue
		}
		seen[pid] = struct{}{}
		ids = append(ids, pid)
	}
	out := make(map[string]inventory.ProductStockSettings, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+productStockSettingsColumns+`
		FROM product_stock_settings WHERE product_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("product_stock_settings: list: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		s, err := scanProductStockSettings(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("product_stock_settings: list scan: %w", err)
		}
		out[s.ProductID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("product_stock_settings: list rows: %w", err)
	}
	return out, nil
}

// HiddenAtZeroStock returns the ids, of those given, that are left out of
// listings at zero stock right now (PR-1983; same rule as the search
// filter). Product blocks use it.
func (r *ProductStockSettingsRepo) HiddenAtZeroStock(ctx context.Context, productIDs []string) (map[string]bool, error) {
	ids := make([]string, 0, len(productIDs))
	for _, pid := range productIDs {
		if id.IsUUID(pid) {
			ids = append(ids, pid)
		}
	}
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT p.id FROM products p
		WHERE p.id = ANY($1::uuid[]) AND `+zeroStockHiddenSQL("p"), ids)
	if err != nil {
		return nil, fmt.Errorf("product_stock_settings: hidden at zero stock: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("product_stock_settings: hidden scan: %w", err)
		}
		out[pid] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("product_stock_settings: hidden rows: %w", err)
	}
	return out, nil
}

// SaveProductStockSettings upserts the product's rules.
func (r *ProductStockSettingsRepo) SaveProductStockSettings(ctx context.Context, s inventory.ProductStockSettings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	var backorders interface{}
	if s.Backorders != inventory.BackorderInherit {
		backorders = string(s.Backorders)
	}
	var limit interface{}
	if s.BackorderLimit != nil {
		limit = *s.BackorderLimit
	}
	var display interface{}
	if s.ZeroStockDisplay != inventory.ZeroStockInherit {
		display = string(s.ZeroStockDisplay)
	}
	var backInStock interface{}
	if s.BackInStock != inventory.BackInStockInherit {
		backInStock = string(s.BackInStock)
	}
	var track interface{}
	if s.TrackStock != inventory.TrackStockInherit {
		track = string(s.TrackStock)
	}
	const q = `INSERT INTO product_stock_settings (product_id, backorders, backorder_limit, zero_stock_display, back_in_stock, track_stock, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (product_id) DO UPDATE SET
			backorders = EXCLUDED.backorders,
			backorder_limit = EXCLUDED.backorder_limit,
			zero_stock_display = EXCLUDED.zero_stock_display,
			back_in_stock = EXCLUDED.back_in_stock,
			track_stock = EXCLUDED.track_stock,
			updated_at = EXCLUDED.updated_at`
	if _, err := r.db.ExecContext(ctx, q, s.ProductID, backorders, limit, display, backInStock, track, time.Now().UTC()); err != nil {
		return fmt.Errorf("product_stock_settings: save: %w", err)
	}
	return nil
}

func scanProductStockSettings(scan func(dest ...interface{}) error) (inventory.ProductStockSettings, error) {
	var s inventory.ProductStockSettings
	var mode, display, backInStock, track string
	var limit sql.NullInt64
	if err := scan(&s.ProductID, &mode, &limit, &display, &backInStock, &track); err != nil {
		return inventory.ProductStockSettings{}, err
	}
	s.Backorders = inventory.BackorderMode(mode)
	s.ZeroStockDisplay = inventory.ZeroStockDisplay(display)
	s.BackInStock = inventory.BackInStockMode(backInStock)
	s.TrackStock = inventory.TrackStockMode(track)
	if limit.Valid {
		n := int(limit.Int64)
		s.BackorderLimit = &n
	}
	return s, nil
}
