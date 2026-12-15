package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// Compile-time check that StoreRepo implements store.StoreCopier.
var _ store.StoreCopier = (*StoreRepo)(nil)

// storeCopyStatements copy per-store settings rows from $1 (source id) to
// $2 (new store id). Keep the list in sync with PR-1986 (what is copied).
// Not copied: prices, price_history, tax_rates, product data, audit log.
var storeCopyStatements = []struct {
	table string
	sql   string
}{
	{"store_identities", `INSERT INTO store_identities (store_id, legal_name, phone, hours, email_general, email_sales, email_support, updated_at)
		SELECT $2, legal_name, phone, hours, email_general, email_sales, email_support, now()
		FROM store_identities WHERE store_id = $1`},
	{"store_addresses", `INSERT INTO store_addresses (store_id, role, line1, line2, city, region, postcode, country, phone)
		SELECT $2, role, line1, line2, city, region, postcode, country, phone
		FROM store_addresses WHERE store_id = $1`},
	{"store_tax_identifiers", `INSERT INTO store_tax_identifiers (store_id, type, value)
		SELECT $2, type, value FROM store_tax_identifiers WHERE store_id = $1`},
	{"store_site_identities", `INSERT INTO store_site_identities (store_id, title, tagline, logo_media_id, favicon_media_id, logo_cleared, favicon_cleared, updated_at)
		SELECT $2, title, tagline, logo_media_id, favicon_media_id, logo_cleared, favicon_cleared, now()
		FROM store_site_identities WHERE store_id = $1`},
	{"email_templates", `INSERT INTO email_templates (id, store_id, name, locale, subject, body, updated_at, updated_by)
		SELECT gen_random_uuid(), $2, name, locale, subject, body, now(), updated_by
		FROM email_templates WHERE store_id = $1`},
	{"checkout_method_settings", `INSERT INTO checkout_method_settings (kind, code, store_id, enabled, title, sort_order, allowed_countries, min_order_total, max_order_total, fields, updated_at)
		SELECT kind, code, $2, enabled, title, sort_order, allowed_countries, min_order_total, max_order_total, fields, now()
		FROM checkout_method_settings WHERE store_id = $1`},
	// Store-scoped config keys are "store::<id>::<key>".
	{"config", `INSERT INTO config (key, value)
		SELECT 'store::' || $2 || '::' || substr(key, length('store::' || $1 || '::') + 1), value
		FROM config WHERE left(key, length('store::' || $1 || '::')) = 'store::' || $1 || '::'`},
}

// CopySettings inserts target and copies sourceID's per-store settings to it
// in one transaction (PR-1986).
func (r *StoreRepo) CopySettings(ctx context.Context, sourceID string, target *store.Store) error {
	if target == nil {
		return fmt.Errorf("store_repo: copy: target must not be nil")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store_repo: copy: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM stores WHERE id = $1 FOR SHARE`, sourceID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.NotFound("store not found")
	}
	if err != nil {
		return fmt.Errorf("store_repo: copy: find source: %w", err)
	}

	const insertStore = `INSERT INTO stores (id, code, name, currency, country, language, domain, is_default, created_at, updated_at, extra_languages)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`
	if _, err := tx.ExecContext(ctx, insertStore,
		target.ID, target.Code, target.Name, target.Currency, target.Country, target.Language, target.Domain, target.IsDefault,
		target.CreatedAt, target.UpdatedAt, storeExtraLanguages(target),
	); err != nil {
		if cerr := storeUniqueConflict(err); cerr != nil {
			return cerr
		}
		return fmt.Errorf("store_repo: copy: insert store: %w", err)
	}

	for _, st := range storeCopyStatements {
		if _, err := tx.ExecContext(ctx, st.sql, sourceID, target.ID); err != nil {
			return fmt.Errorf("store_repo: copy %s: %w", st.table, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store_repo: copy: commit: %w", err)
	}
	return nil
}
