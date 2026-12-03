package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

var _ catalog.ConfigurableVariantBindingRepository = (*ConfigurableVariantBindingRepo)(nil)

// ConfigurableVariantBindingRepo stores which variant a full option
// combination sells. WithTx is adapter-only.
type ConfigurableVariantBindingRepo struct {
	db *sql.DB
	tx *sql.Tx
}

// NewConfigurableVariantBindingRepo returns a repo backed by db.
func NewConfigurableVariantBindingRepo(db *sql.DB) (*ConfigurableVariantBindingRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewConfigurableVariantBindingRepo: nil *sql.DB")
	}
	return &ConfigurableVariantBindingRepo{db: db}, nil
}

// WithTx returns a repo bound to the given transaction.
func (r *ConfigurableVariantBindingRepo) WithTx(tx *sql.Tx) catalog.ConfigurableVariantBindingRepository {
	return &ConfigurableVariantBindingRepo{db: r.db, tx: tx}
}

func (r *ConfigurableVariantBindingRepo) queryer() configurableQueryer {
	if r.tx != nil {
		return r.tx
	}
	return r.db
}

func mapConfigurableBindingError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23503":
		return apperror.Validation("configurable variant binding references a missing variant or product")
	case "23505", "23514":
		return apperror.Validation("configurable variant binding constraint violation")
	case "22P02":
		return apperror.Validation("invalid configurable variant binding id")
	default:
		return err
	}
}

// ListByProductID returns bindings for productID.
// A stored combination_key that does not match its value rows is an error.
func (r *ConfigurableVariantBindingRepo) ListByProductID(ctx context.Context, productID string) ([]catalog.ConfigurableVariantBinding, error) {
	if productID == "" {
		return nil, fmt.Errorf("configurable_variant_binding_repo: list: empty product id")
	}
	const q = `
		SELECT b.variant_id, b.product_id, b.combination_key, v.option_code, v.value_code
		FROM configurable_variant_bindings b
		LEFT JOIN configurable_variant_binding_values v ON v.variant_id = b.variant_id
		WHERE b.product_id = $1
		ORDER BY b.variant_id, v.option_code`
	rows, err := r.queryer().QueryContext(ctx, q, productID)
	if err != nil {
		if mapped := mapConfigurableBindingError(err); mapped != err {
			return nil, mapped
		}
		return nil, fmt.Errorf("configurable_variant_binding_repo: list: %w", err)
	}
	defer rows.Close()
	out := []catalog.ConfigurableVariantBinding{}
	index := map[string]int{}
	storedKey := map[string]string{}
	for rows.Next() {
		var variantID, ownerID, combinationKey string
		var optionCode, valueCode sql.NullString
		if err := rows.Scan(&variantID, &ownerID, &combinationKey, &optionCode, &valueCode); err != nil {
			return nil, fmt.Errorf("configurable_variant_binding_repo: scan: %w", err)
		}
		i, ok := index[variantID]
		if !ok {
			i = len(out)
			index[variantID] = i
			storedKey[variantID] = combinationKey
			out = append(out, catalog.ConfigurableVariantBinding{ProductID: ownerID, VariantID: variantID})
		}
		if optionCode.Valid && valueCode.Valid {
			out[i].Selections = append(out[i].Selections, catalog.ConfigurableSelection{
				OptionCode: optionCode.String,
				ValueCode:  valueCode.String,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("configurable_variant_binding_repo: rows: %w", err)
	}
	for _, binding := range out {
		key, err := catalog.CombinationKey(binding.Selections)
		if err != nil || key != storedKey[binding.VariantID] {
			return nil, fmt.Errorf("configurable_variant_binding_repo: binding %s combination does not match its values", binding.VariantID)
		}
	}
	return out, nil
}

// CountByProductID returns how many bindings belong to productID.
func (r *ConfigurableVariantBindingRepo) CountByProductID(ctx context.Context, productID string) (int, error) {
	if productID == "" {
		return 0, fmt.Errorf("configurable_variant_binding_repo: count: empty product id")
	}
	var n int
	err := r.queryer().QueryRowContext(ctx, `SELECT COUNT(*) FROM configurable_variant_bindings WHERE product_id = $1`, productID).Scan(&n)
	if err != nil {
		if mapped := mapConfigurableBindingError(err); mapped != err {
			return 0, mapped
		}
		return 0, fmt.Errorf("configurable_variant_binding_repo: count: %w", err)
	}
	return n, nil
}

// FindByProductIDAndCombinationKey returns the variant for one stored key.
// A missing row returns an empty id and no error. A key that does not match
// its value rows is an error, the same rule as ListByProductID.
func (r *ConfigurableVariantBindingRepo) FindByProductIDAndCombinationKey(ctx context.Context, productID, combinationKey string) (string, error) {
	if productID == "" || strings.TrimSpace(combinationKey) == "" {
		return "", fmt.Errorf("configurable_variant_binding_repo: find: empty product id or combination key")
	}
	rows, err := r.queryer().QueryContext(ctx, `
		SELECT b.variant_id, v.option_code, v.value_code
		FROM configurable_variant_bindings b
		LEFT JOIN configurable_variant_binding_values v ON v.variant_id = b.variant_id
		WHERE b.product_id = $1 AND b.combination_key = $2
		ORDER BY v.option_code`, productID, combinationKey)
	if err != nil {
		if mapped := mapConfigurableBindingError(err); mapped != err {
			return "", mapped
		}
		return "", fmt.Errorf("configurable_variant_binding_repo: find: %w", err)
	}
	defer rows.Close()
	var variantID string
	var selections []catalog.ConfigurableSelection
	found := false
	for rows.Next() {
		var id string
		var optionCode, valueCode sql.NullString
		if err := rows.Scan(&id, &optionCode, &valueCode); err != nil {
			return "", fmt.Errorf("configurable_variant_binding_repo: find scan: %w", err)
		}
		if !found {
			variantID = id
			found = true
		}
		if optionCode.Valid && valueCode.Valid {
			selections = append(selections, catalog.ConfigurableSelection{OptionCode: optionCode.String, ValueCode: valueCode.String})
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("configurable_variant_binding_repo: find rows: %w", err)
	}
	if !found {
		return "", nil
	}
	key, err := catalog.CombinationKey(selections)
	if err != nil || key != combinationKey {
		return "", fmt.Errorf("configurable_variant_binding_repo: binding %s combination does not match its values", variantID)
	}
	return variantID, nil
}

// Replace deletes the product's bindings and inserts bindings.
// The repo must already be bound with WithTx.
func (r *ConfigurableVariantBindingRepo) Replace(ctx context.Context, productID string, bindings []catalog.ConfigurableVariantBinding) error {
	if productID == "" {
		return fmt.Errorf("configurable_variant_binding_repo: replace: empty product id")
	}
	if r.tx == nil {
		return fmt.Errorf("configurable_variant_binding_repo: replace: transaction required")
	}
	for _, binding := range bindings {
		if binding.ProductID != productID {
			return apperror.Validation("binding product id does not match")
		}
	}
	if _, err := r.queryer().ExecContext(ctx, `DELETE FROM configurable_variant_bindings WHERE product_id = $1`, productID); err != nil {
		if mapped := mapConfigurableBindingError(err); mapped != err {
			return mapped
		}
		return fmt.Errorf("configurable_variant_binding_repo: delete: %w", err)
	}
	const insertBinding = `INSERT INTO configurable_variant_bindings (variant_id, product_id, combination_key) VALUES ($1, $2, $3)`
	const insertValue = `INSERT INTO configurable_variant_binding_values (variant_id, option_code, value_code) VALUES ($1, $2, $3)`
	for _, binding := range bindings {
		key, err := catalog.CombinationKey(binding.Selections)
		if err != nil {
			return apperror.Validation(err.Error())
		}
		if _, err := r.queryer().ExecContext(ctx, insertBinding, binding.VariantID, binding.ProductID, key); err != nil {
			if mapped := mapConfigurableBindingError(err); mapped != err {
				return mapped
			}
			return fmt.Errorf("configurable_variant_binding_repo: insert: %w", err)
		}
		for _, sel := range binding.Selections {
			if _, err := r.queryer().ExecContext(ctx, insertValue, binding.VariantID, sel.OptionCode, sel.ValueCode); err != nil {
				if mapped := mapConfigurableBindingError(err); mapped != err {
					return mapped
				}
				return fmt.Errorf("configurable_variant_binding_repo: insert value: %w", err)
			}
		}
	}
	return nil
}
