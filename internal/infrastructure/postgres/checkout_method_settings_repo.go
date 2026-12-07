package postgres

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
)

var _ checkoutmethod.Repository = (*CheckoutMethodSettingsRepo)(nil)

type CheckoutMethodSettingsRepo struct {
	db        *sql.DB
	schemaFor func(checkoutmethod.Kind, string) checkoutmethod.Schema
}

// NewCheckoutMethodSettingsRepo requires a schema lookup. Return an empty schema
// for unregistered methods to allow common settings while suppressing all custom fields.
func NewCheckoutMethodSettingsRepo(db *sql.DB, schemaFor func(checkoutmethod.Kind, string) checkoutmethod.Schema) (*CheckoutMethodSettingsRepo, error) {
	if db == nil {
		return nil, errors.New("checkout method settings repository requires a database")
	}
	if schemaFor == nil {
		return nil, errors.New("checkout method settings repository requires a schema lookup")
	}
	return &CheckoutMethodSettingsRepo{db: db, schemaFor: schemaFor}, nil
}

const checkoutMethodSettingsColumns = `kind, code, COALESCE(store_id, ''), enabled, title, sort_order,
 allowed_countries, min_order_total, max_order_total, fields, updated_at, revision`

const checkoutMethodSettingsKey = `kind = $1 AND code = $2 AND store_id IS NOT DISTINCT FROM NULLIF($3, '')`

func (r *CheckoutMethodSettingsRepo) List(ctx context.Context, kind checkoutmethod.Kind) ([]checkoutmethod.Settings, error) {
	if !kind.IsValid() {
		return nil, fmt.Errorf("invalid checkout method kind %q", kind)
	}
	const query = `SELECT ` + checkoutMethodSettingsColumns + ` FROM checkout_method_settings AS settings
 WHERE kind = $1 ORDER BY code, settings.store_id NULLS FIRST`
	rows, err := r.db.QueryContext(ctx, query, kind)
	if err != nil {
		return nil, fmt.Errorf("list checkout method settings: %w", err)
	}
	defer rows.Close()

	var result []checkoutmethod.Settings
	for rows.Next() {
		settings, err := r.scanCheckoutMethodSettings(rows)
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

func (r *CheckoutMethodSettingsRepo) Get(ctx context.Context, kind checkoutmethod.Kind, code, storeID string) (*checkoutmethod.Settings, error) {
	if err := (&checkoutmethod.Settings{Kind: kind, Code: code}).Normalize(); err != nil {
		return nil, err
	}
	const query = `SELECT ` + checkoutMethodSettingsColumns + ` FROM checkout_method_settings WHERE ` + checkoutMethodSettingsKey
	settings, err := r.scanCheckoutMethodSettings(r.db.QueryRowContext(ctx, query, kind, code, storeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get checkout method settings: %w", err)
	}
	return &settings, nil
}

func (r *CheckoutMethodSettingsRepo) Upsert(ctx context.Context, settings checkoutmethod.Settings) error {
	if err := settings.Normalize(); err != nil {
		return err
	}
	fields, err := r.schemaFor(settings.Kind, settings.Code).NormalizeFields(&settings)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("encode checkout method fields: %w", err)
	}

	if len(encoded) > 64*1024 {
		return fmt.Errorf("checkout method fields exceed 64 KiB")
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
 revision = nextval('checkout_method_settings_revision_seq')`
	_, err = r.db.ExecContext(ctx, query, settings.Kind, settings.Code, settings.StoreID, settings.Enabled,
		settings.Title, settings.SortOrder, countries, settings.MinOrderTotal, settings.MaxOrderTotal, encoded)
	if err != nil {
		return fmt.Errorf("upsert checkout method settings: %w", err)
	}
	return nil
}

func (r *CheckoutMethodSettingsRepo) Delete(ctx context.Context, kind checkoutmethod.Kind, code, storeID string) error {
	if err := (&checkoutmethod.Settings{Kind: kind, Code: code}).Normalize(); err != nil {
		return err
	}
	const query = `DELETE FROM checkout_method_settings WHERE ` + checkoutMethodSettingsKey
	if _, err := r.db.ExecContext(ctx, query, kind, code, storeID); err != nil {
		return fmt.Errorf("delete checkout method settings: %w", err)
	}
	return nil
}

func (r *CheckoutMethodSettingsRepo) scanCheckoutMethodSettings(row interface{ Scan(...any) error }) (checkoutmethod.Settings, error) {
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
	settings.Fields = r.schemaFor(settings.Kind, settings.Code).PublicFields(&settings)
	return settings, nil
}
