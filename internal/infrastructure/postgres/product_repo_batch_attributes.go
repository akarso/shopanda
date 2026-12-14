package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

var _ catalog.ProductAttributeBatchWriter = (*ProductRepo)(nil)

// SetAttributes merges values into the attributes of every product in ids
// (PR-1985). One UPDATE with jsonb ||, so keys not in values and every other
// column stay untouched. Runs in the bound transaction, or in its own when
// the repo is not bound. When a product is missing, nothing is written.
func (r *ProductRepo) SetAttributes(ctx context.Context, ids []string, values map[string]interface{}) error {
	unique := uniqueNonEmptyIDs(ids)
	if len(unique) == 0 || len(values) == 0 {
		return nil
	}
	patch, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("product_repo: marshal attribute patch: %w", err)
	}

	tx := r.tx
	if tx == nil {
		tx, err = r.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("product_repo: set attributes begin: %w", err)
		}
		defer tx.Rollback()
	}

	const q = `UPDATE products
		SET attributes = COALESCE(attributes, '{}'::jsonb) || $1::jsonb, updated_at = $2
		WHERE id = ANY($3)`
	result, err := tx.ExecContext(ctx, q, patch, time.Now().UTC(), unique)
	if err != nil {
		return fmt.Errorf("product_repo: set attributes: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("product_repo: set attributes rows affected: %w", err)
	}
	if int(rows) != len(unique) {
		return apperror.NotFound(fmt.Sprintf("%d of %d selected products were not found", len(unique)-int(rows), len(unique)))
	}
	if r.tx == nil {
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("product_repo: set attributes commit: %w", err)
		}
	}
	return nil
}

func uniqueNonEmptyIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
