package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

// Compile-time check that ConfigurableOptionRepo implements the domain port.
var _ catalog.ConfigurableOptionRepository = (*ConfigurableOptionRepo)(nil)

// ConfigurableOptionRepo stores shopper-facing choices for a configurable product.
// WithTx is adapter-only. The domain port does not declare it.
type ConfigurableOptionRepo struct {
	db *sql.DB
	tx *sql.Tx
}

type configurableQueryer interface {
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

// NewConfigurableOptionRepo returns a repo backed by db.
func NewConfigurableOptionRepo(db *sql.DB) (*ConfigurableOptionRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewConfigurableOptionRepo: nil *sql.DB")
	}
	return &ConfigurableOptionRepo{db: db}, nil
}

// WithTx returns a repo bound to the given transaction.
func (r *ConfigurableOptionRepo) WithTx(tx *sql.Tx) catalog.ConfigurableOptionRepository {
	return &ConfigurableOptionRepo{db: r.db, tx: tx}
}

func (r *ConfigurableOptionRepo) queryer() configurableQueryer {
	if r.tx != nil {
		return r.tx
	}
	return r.db
}

func mapConfigurableOptionError(err error, valueRow bool) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23503":
		if valueRow {
			return apperror.Validation("configurable option value references a missing option")
		}
		return apperror.NotFound("product not found")
	case "23505", "23514":
		return apperror.Validation("configurable option constraint violation")
	case "22P02":
		if valueRow {
			return apperror.Validation("invalid option id")
		}
		return apperror.Validation("invalid product id")
	default:
		return err
	}
}

// ListByProductID returns options and their values ordered by position.
func (r *ConfigurableOptionRepo) ListByProductID(ctx context.Context, productID string) ([]catalog.ConfigurableOption, error) {
	if productID == "" {
		return nil, fmt.Errorf("configurable_option_repo: list: empty product id")
	}
	const q = `SELECT o.id, o.product_id, o.code, o.label, o.position,
			v.id, v.option_id, v.code, v.label, v.position
		FROM configurable_options o
		LEFT JOIN configurable_option_values v ON v.option_id = o.id
		WHERE o.product_id = $1
		ORDER BY o.position ASC, v.position ASC NULLS LAST`
	rows, err := r.queryer().QueryContext(ctx, q, productID)
	if err != nil {
		if mapped := mapConfigurableOptionError(err, false); mapped != err {
			return nil, mapped
		}
		return nil, fmt.Errorf("configurable_option_repo: list: %w", err)
	}
	defer rows.Close()

	out := []catalog.ConfigurableOption{}
	index := map[string]int{}
	for rows.Next() {
		var option catalog.ConfigurableOption
		var valueID, valueOptionID, valueCode, valueLabel sql.NullString
		var valuePosition sql.NullInt64
		if err := rows.Scan(
			&option.ID, &option.ProductID, &option.Code, &option.Label, &option.Position,
			&valueID, &valueOptionID, &valueCode, &valueLabel, &valuePosition,
		); err != nil {
			return nil, fmt.Errorf("configurable_option_repo: list scan: %w", err)
		}
		i, ok := index[option.ID]
		if !ok {
			option.Values = []catalog.ConfigurableOptionValue{}
			out = append(out, option)
			i = len(out) - 1
			index[option.ID] = i
		}
		if !valueID.Valid {
			continue
		}
		out[i].Values = append(out[i].Values, catalog.ConfigurableOptionValue{
			ID:       valueID.String,
			OptionID: valueOptionID.String,
			Code:     valueCode.String,
			Label:    valueLabel.String,
			Position: int(valuePosition.Int64),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("configurable_option_repo: list rows: %w", err)
	}
	return out, nil
}

// CountByProductID returns how many option rows belong to the product.
func (r *ConfigurableOptionRepo) CountByProductID(ctx context.Context, productID string) (int, error) {
	if productID == "" {
		return 0, fmt.Errorf("configurable_option_repo: count: empty product id")
	}
	const q = `SELECT COUNT(*) FROM configurable_options WHERE product_id = $1`
	var n int
	if err := r.queryer().QueryRowContext(ctx, q, productID).Scan(&n); err != nil {
		if mapped := mapConfigurableOptionError(err, false); mapped != err {
			return 0, mapped
		}
		return 0, fmt.Errorf("configurable_option_repo: count: %w", err)
	}
	return n, nil
}

// Replace deletes the product's options and inserts options. An empty set clears them.
// The repo must already be bound with WithTx. Delete and insert share that
// transaction, so a later constraint error rolls back with the caller's Rollback.
func (r *ConfigurableOptionRepo) Replace(ctx context.Context, productID string, options []catalog.ConfigurableOption) error {
	if productID == "" {
		return fmt.Errorf("configurable_option_repo: replace: empty product id")
	}
	if r.tx == nil {
		return fmt.Errorf("configurable_option_repo: replace: transaction required")
	}
	for _, option := range options {
		if option.ProductID != productID {
			return apperror.Validation("option product id does not match")
		}
	}
	if _, err := r.queryer().ExecContext(ctx, `DELETE FROM configurable_options WHERE product_id = $1`, productID); err != nil {
		if mapped := mapConfigurableOptionError(err, false); mapped != err {
			return mapped
		}
		return fmt.Errorf("configurable_option_repo: delete: %w", err)
	}
	const insertOption = `INSERT INTO configurable_options (id, product_id, code, label, position)
		VALUES ($1, $2, $3, $4, $5)`
	const insertValue = `INSERT INTO configurable_option_values (id, option_id, code, label, position)
		VALUES ($1, $2, $3, $4, $5)`
	for _, option := range options {
		if _, err := r.queryer().ExecContext(ctx, insertOption, option.ID, option.ProductID, option.Code, option.Label, option.Position); err != nil {
			if mapped := mapConfigurableOptionError(err, false); mapped != err {
				return mapped
			}
			return fmt.Errorf("configurable_option_repo: insert option: %w", err)
		}
		for _, value := range option.Values {
			if _, err := r.queryer().ExecContext(ctx, insertValue, value.ID, value.OptionID, value.Code, value.Label, value.Position); err != nil {
				if mapped := mapConfigurableOptionError(err, true); mapped != err {
					return mapped
				}
				return fmt.Errorf("configurable_option_repo: insert value: %w", err)
			}
		}
	}
	return nil
}
