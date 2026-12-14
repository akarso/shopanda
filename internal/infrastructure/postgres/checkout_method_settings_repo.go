package postgres

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	_ checkoutmethod.RawRepository            = (*CheckoutMethodSettingsRepo)(nil)
	_ checkoutmethod.ConditionalRawRepository = (*CheckoutMethodSettingsRepo)(nil)
)

type CheckoutMethodSettingsRepo struct {
	db *sql.DB
}

// NewCheckoutMethodSettingsRepo creates raw storage for the domain schema repository.
func NewCheckoutMethodSettingsRepo(db *sql.DB) (*CheckoutMethodSettingsRepo, error) {
	if db == nil {
		return nil, errors.New("checkout method settings repository requires a database")
	}
	return &CheckoutMethodSettingsRepo{db: db}, nil
}

const checkoutMethodSettingsColumns = `kind, code, COALESCE(store_id, ''), enabled, title, sort_order,
 allowed_countries, min_order_total, max_order_total, fields, updated_at, revision`

const checkoutMethodSettingsKey = `kind = $1 AND code = $2 AND store_id IS NOT DISTINCT FROM NULLIF($3, '')`

func (r *CheckoutMethodSettingsRepo) ListRaw(ctx context.Context, kind checkoutmethod.Kind) ([]checkoutmethod.Settings, error) {
	const query = `SELECT ` + checkoutMethodSettingsColumns + ` FROM checkout_method_settings AS settings
 WHERE kind = $1 ORDER BY code, settings.store_id NULLS FIRST`
	return r.listSettings(ctx, query, kind)
}

func (r *CheckoutMethodSettingsRepo) ListForStoreRaw(ctx context.Context, kind checkoutmethod.Kind, storeID string) ([]checkoutmethod.Settings, error) {
	const query = `SELECT ` + checkoutMethodSettingsColumns + ` FROM checkout_method_settings AS settings
 WHERE kind=$1 AND (store_id IS NULL OR store_id=NULLIF($2,'')) ORDER BY code, settings.store_id NULLS FIRST`
	return r.listSettings(ctx, query, kind, storeID)
}

func (r *CheckoutMethodSettingsRepo) listSettings(ctx context.Context, query string, args ...any) ([]checkoutmethod.Settings, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list checkout method settings: %w", err)
	}
	defer rows.Close()

	var result []checkoutmethod.Settings
	for rows.Next() {
		settings, err := scanCheckoutMethodSettings(rows)
		if err != nil {
			return nil, fmt.Errorf("scan checkout method settings: %w", err)
		}
		result = append(result, settings)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checkout method settings: %w", err)
	}
	return result, nil
}

func (r *CheckoutMethodSettingsRepo) GetRaw(ctx context.Context, kind checkoutmethod.Kind, code, storeID string) (*checkoutmethod.Settings, error) {
	const query = `SELECT ` + checkoutMethodSettingsColumns + ` FROM checkout_method_settings WHERE ` + checkoutMethodSettingsKey
	settings, err := scanCheckoutMethodSettings(r.db.QueryRowContext(ctx, query, kind, code, storeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get checkout method settings: %w", err)
	}
	return &settings, nil
}

func (r *CheckoutMethodSettingsRepo) UpsertRaw(ctx context.Context, settings checkoutmethod.Settings) (int64, error) {
	fields := settings.Fields
	if fields == nil {
		fields = map[string]any{}
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return 0, fmt.Errorf("encode checkout method fields: %w", err)
	}

	var countries []string
	if settings.AllowedCountries != nil {
		countries = *settings.AllowedCountries
	}
	const query = `INSERT INTO checkout_method_settings
 (kind, code, store_id, enabled, title, sort_order, allowed_countries, min_order_total, max_order_total, fields)
 VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, $8, $9, $10)
 ON CONFLICT (kind, code, store_id) DO UPDATE SET
 enabled = EXCLUDED.enabled, title = EXCLUDED.title, sort_order = EXCLUDED.sort_order,
 allowed_countries = EXCLUDED.allowed_countries, min_order_total = EXCLUDED.min_order_total,
 max_order_total = EXCLUDED.max_order_total, fields = EXCLUDED.fields, updated_at = now(),
 revision = nextval('checkout_method_settings_revision_seq') RETURNING revision`
	var revision int64
	err = r.db.QueryRowContext(ctx, query, settings.Kind, settings.Code, settings.StoreID, settings.Enabled,
		settings.Title, settings.SortOrder, countries, settings.MinOrderTotal, settings.MaxOrderTotal, encoded).Scan(&revision)
	if err != nil {
		return 0, fmt.Errorf("upsert checkout method settings: %w", err)
	}
	return revision, nil
}

// UpsertIfRaw inserts when expectedRevision is 0 and the row is absent, otherwise
// replaces the row only while its revision still equals expectedRevision.
func (r *CheckoutMethodSettingsRepo) UpsertIfRaw(ctx context.Context, settings checkoutmethod.Settings, expectedRevision int64) (int64, bool, error) {
	fields := settings.Fields
	if fields == nil {
		fields = map[string]any{}
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return 0, false, fmt.Errorf("encode checkout method fields: %w", err)
	}
	var countries []string
	if settings.AllowedCountries != nil {
		countries = *settings.AllowedCountries
	}
	var query string
	var args []any
	if expectedRevision == 0 {
		query = `INSERT INTO checkout_method_settings
 (kind, code, store_id, enabled, title, sort_order, allowed_countries, min_order_total, max_order_total, fields)
 VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, $8, $9, $10)
 ON CONFLICT (kind, code, store_id) DO NOTHING RETURNING revision`
		args = []any{settings.Kind, settings.Code, settings.StoreID, settings.Enabled, settings.Title, settings.SortOrder,
			countries, settings.MinOrderTotal, settings.MaxOrderTotal, encoded}
	} else {
		query = `UPDATE checkout_method_settings SET enabled = $4, title = $5, sort_order = $6,
 allowed_countries = $7, min_order_total = $8, max_order_total = $9, fields = $10, updated_at = now(),
 revision = nextval('checkout_method_settings_revision_seq')
 WHERE ` + checkoutMethodSettingsKey + ` AND revision = $11 RETURNING revision`
		args = []any{settings.Kind, settings.Code, settings.StoreID, settings.Enabled, settings.Title, settings.SortOrder,
			countries, settings.MinOrderTotal, settings.MaxOrderTotal, encoded, expectedRevision}
	}
	var revision int64
	err = r.db.QueryRowContext(ctx, query, args...).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			// The store was deleted between the admin's check and this write.
			return 0, false, apperror.NotFound("store not found")
		}
		return 0, false, fmt.Errorf("conditional upsert checkout method settings: %w", err)
	}
	return revision, true, nil
}

// DeleteIfRaw deletes the row only while its revision still equals expectedRevision.
func (r *CheckoutMethodSettingsRepo) DeleteIfRaw(ctx context.Context, kind checkoutmethod.Kind, code, storeID string, expectedRevision int64) (bool, error) {
	const query = `DELETE FROM checkout_method_settings WHERE ` + checkoutMethodSettingsKey + ` AND revision = $4`
	res, err := r.db.ExecContext(ctx, query, kind, code, storeID, expectedRevision)
	if err != nil {
		return false, fmt.Errorf("conditional delete checkout method settings: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("conditional delete checkout method settings: %w", err)
	}
	return n > 0, nil
}

func (r *CheckoutMethodSettingsRepo) DeleteRaw(ctx context.Context, kind checkoutmethod.Kind, code, storeID string) error {
	const query = `DELETE FROM checkout_method_settings WHERE ` + checkoutMethodSettingsKey
	if _, err := r.db.ExecContext(ctx, query, kind, code, storeID); err != nil {
		return fmt.Errorf("delete checkout method settings: %w", err)
	}
	return nil
}

func scanCheckoutMethodSettings(row interface{ Scan(...any) error }) (checkoutmethod.Settings, error) {
	var settings checkoutmethod.Settings
	var countries []string
	var fields []byte
	if err := row.Scan(&settings.Kind, &settings.Code, &settings.StoreID, &settings.Enabled, &settings.Title,
		&settings.SortOrder, pgTypeScanner(&countries), &settings.MinOrderTotal, &settings.MaxOrderTotal, &fields, &settings.UpdatedAt, &settings.Revision); err != nil {
		return checkoutmethod.Settings{}, err
	}
	if countries != nil {
		settings.AllowedCountries = &countries
	}
	decoder := json.NewDecoder(bytes.NewReader(fields))
	decoder.UseNumber()
	if err := decoder.Decode(&settings.Fields); err != nil {
		return checkoutmethod.Settings{}, fmt.Errorf("decode checkout method fields: %w", err)
	}
	return settings, nil
}
