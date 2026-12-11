package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// maxSkippedSKUs caps the SKUs a relabel reports for rows it left alone.
const maxSkippedSKUs = 5

// Rows of the scope whose currency is not the store currency ($1 store, $2
// currency, $3 include global rows). Alias p is the price row.
const wrongCurrencyWhere = `p.currency <> $2 AND (p.store_id = $1 OR ($3 AND p.store_id = ''))`

// A row is movable when the variant has no other price row in that store:
// no row already in the target currency and no second wrong row.
const soleRowForStore = `NOT EXISTS (
	SELECT 1 FROM prices o
	WHERE o.variant_id = p.variant_id AND o.store_id = p.store_id AND o.id <> p.id)`

var _ pricing.CurrencyRelabeler = (*PriceCurrencyRepo)(nil)

// PriceCurrencyRepo finds and relabels price rows in the wrong currency.
type PriceCurrencyRepo struct {
	db *sql.DB
}

// NewPriceCurrencyRepo returns a PriceCurrencyRepo backed by db.
func NewPriceCurrencyRepo(db *sql.DB) (*PriceCurrencyRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewPriceCurrencyRepo: nil *sql.DB")
	}
	return &PriceCurrencyRepo{db: db}, nil
}

// CurrencyMix counts wrong-currency rows per currency.
func (r *PriceCurrencyRepo) CurrencyMix(ctx context.Context, scope pricing.CurrencyRelabelScope) ([]pricing.CurrencyMix, error) {
	q := `SELECT p.currency,
			COUNT(*) FILTER (WHERE p.store_id <> ''),
			COUNT(*) FILTER (WHERE p.store_id = ''),
			COUNT(*) FILTER (WHERE ` + soleRowForStore + `)
		FROM prices p
		WHERE ` + wrongCurrencyWhere + `
		GROUP BY p.currency
		ORDER BY p.currency`
	rows, err := r.db.QueryContext(ctx, q, scope.StoreID, scope.Currency, scope.IncludeGlobal)
	if err != nil {
		return nil, fmt.Errorf("price_currency_repo: mix: %w", err)
	}
	defer rows.Close()
	var out []pricing.CurrencyMix
	for rows.Next() {
		var m pricing.CurrencyMix
		if err := rows.Scan(&m.Currency, &m.StoreRows, &m.GlobalRows, &m.Movable); err != nil {
			return nil, fmt.Errorf("price_currency_repo: mix: scan: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("price_currency_repo: mix: rows: %w", err)
	}
	return out, nil
}

// RelabelCurrency sets the store currency on every movable wrong-currency
// row, keeps the amount, records a history snapshot per moved row, and
// reports the rows it left alone. All in one transaction.
func (r *PriceCurrencyRepo) RelabelCurrency(ctx context.Context, scope pricing.CurrencyRelabelScope) (pricing.CurrencyRelabelResult, error) {
	var res pricing.CurrencyRelabelResult
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("price_currency_repo: begin: %w", err)
	}
	defer tx.Rollback()

	moved, err := relabelRows(ctx, tx, scope)
	if err != nil {
		return res, err
	}
	now := time.Now().UTC()
	for _, m := range moved {
		if _, err := tx.ExecContext(ctx, `INSERT INTO price_history (id, variant_id, store_id, currency, amount, recorded_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, id.New(), m.VariantID, m.StoreID, scope.Currency, m.Amount, now); err != nil {
			return res, fmt.Errorf("price_currency_repo: record history: %w", err)
		}
	}

	args := []interface{}{scope.StoreID, scope.Currency, scope.IncludeGlobal}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM prices p WHERE `+wrongCurrencyWhere, args...).Scan(&res.Skipped); err != nil {
		return res, fmt.Errorf("price_currency_repo: count skipped: %w", err)
	}
	if res.Skipped > 0 {
		skus, err := skippedSKUs(ctx, tx, args)
		if err != nil {
			return res, err
		}
		res.SkippedSKUs = skus
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("price_currency_repo: commit: %w", err)
	}
	res.Moved = moved
	return res, nil
}

func relabelRows(ctx context.Context, tx *sql.Tx, scope pricing.CurrencyRelabelScope) ([]pricing.RelabeledPrice, error) {
	// The self-join exposes the old currency; RETURNING sees new values on p.
	q := `UPDATE prices p SET currency = $2
		FROM prices old
		JOIN variants v ON v.id = old.variant_id
		WHERE old.id = p.id AND ` + wrongCurrencyWhere + ` AND ` + soleRowForStore + `
		RETURNING p.id, p.variant_id, v.product_id, p.store_id, old.currency, p.amount`
	rows, err := tx.QueryContext(ctx, q, scope.StoreID, scope.Currency, scope.IncludeGlobal)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, apperror.Conflict("prices changed while moving them; reload and try again")
		}
		return nil, fmt.Errorf("price_currency_repo: relabel: %w", err)
	}
	defer rows.Close()
	var moved []pricing.RelabeledPrice
	for rows.Next() {
		var m pricing.RelabeledPrice
		if err := rows.Scan(&m.PriceID, &m.VariantID, &m.ProductID, &m.StoreID, &m.FromCurrency, &m.Amount); err != nil {
			return nil, fmt.Errorf("price_currency_repo: relabel: scan: %w", err)
		}
		moved = append(moved, m)
	}
	if err := rows.Err(); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, apperror.Conflict("prices changed while moving them; reload and try again")
		}
		return nil, fmt.Errorf("price_currency_repo: relabel: rows: %w", err)
	}
	return moved, nil
}

func skippedSKUs(ctx context.Context, tx *sql.Tx, args []interface{}) ([]string, error) {
	q := fmt.Sprintf(`SELECT DISTINCT v.sku FROM prices p JOIN variants v ON v.id = p.variant_id
		WHERE %s ORDER BY v.sku LIMIT %d`, wrongCurrencyWhere, maxSkippedSKUs)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("price_currency_repo: skipped skus: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sku string
		if err := rows.Scan(&sku); err != nil {
			return nil, fmt.Errorf("price_currency_repo: skipped skus: scan: %w", err)
		}
		out = append(out, sku)
	}
	return out, rows.Err()
}
