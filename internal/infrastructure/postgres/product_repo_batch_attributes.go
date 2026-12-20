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

// SetBatch writes change onto every product in ids (PR-1985, PR-1913j). One
// UPDATE: attributes are merged with jsonb ||, so keys not in the change stay;
// tax_class and attribute_group are set only when the change has them; no
// other column changes.
// Runs in the bound transaction, or in its own when the repo is not bound.
// When a product is missing, nothing is written.
func (r *ProductRepo) SetBatch(ctx context.Context, ids []string, change catalog.ProductBatchChange) error {
	unique := uniqueNonEmptyIDs(ids)
	if len(unique) == 0 || (len(change.Attributes) == 0 && change.TaxClass == nil && change.AttributeGroup == nil) {
		return nil
	}
	var patch []byte
	if len(change.Attributes) > 0 {
		var err error
		patch, err = json.Marshal(change.Attributes)
		if err != nil {
			return fmt.Errorf("product_repo: marshal attribute patch: %w", err)
		}
	}
	var taxClass interface{}
	if change.TaxClass != nil {
		taxClass = nullableTaxClass(*change.TaxClass)
	}
	var attributeGroup interface{}
	if change.AttributeGroup != nil {
		attributeGroup = nullableAttributeGroup(*change.AttributeGroup)
	}

	var err error
	tx := r.tx
	if tx == nil {
		tx, err = r.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("product_repo: set attributes begin: %w", err)
		}
		defer tx.Rollback()
	}

	// $1 NULL keeps attributes; $4 false keeps tax_class; $6 false keeps
	// attribute_group.
	const q = `UPDATE products
		SET attributes = CASE WHEN $1::jsonb IS NULL THEN attributes ELSE COALESCE(attributes, '{}'::jsonb) || $1::jsonb END,
			tax_class = CASE WHEN $4 THEN $5::text ELSE tax_class END,
			attribute_group = CASE WHEN $6 THEN $7::text ELSE attribute_group END,
			updated_at = $2
		WHERE id = ANY($3)`
	var patchArg interface{}
	if patch != nil {
		patchArg = string(patch)
	}
	result, err := tx.ExecContext(ctx, q, patchArg, time.Now().UTC(), unique, change.TaxClass != nil, taxClass,
		change.AttributeGroup != nil, attributeGroup)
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
