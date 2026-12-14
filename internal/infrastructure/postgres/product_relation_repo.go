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

var _ catalog.ProductRelationRepository = (*ProductRelationRepo)(nil)

// ProductRelationRepo stores upsell and cross-sell lists (PR-1980).
type ProductRelationRepo struct {
	db *sql.DB
}

// NewProductRelationRepo returns a repo backed by db.
func NewProductRelationRepo(db *sql.DB) (*ProductRelationRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewProductRelationRepo: nil *sql.DB")
	}
	return &ProductRelationRepo{db: db}, nil
}

// ListRelated returns related ids of productID for kind in position order.
func (r *ProductRelationRepo) ListRelated(ctx context.Context, productID string, kind catalog.RelationKind) ([]string, error) {
	many, err := r.ListRelatedForProducts(ctx, []string{productID}, kind)
	if err != nil {
		return nil, err
	}
	if ids := many[productID]; ids != nil {
		return ids, nil
	}
	return []string{}, nil
}

// ListRelatedForProducts returns ordered related ids per product.
func (r *ProductRelationRepo) ListRelatedForProducts(ctx context.Context, productIDs []string, kind catalog.RelationKind) (map[string][]string, error) {
	out := make(map[string][]string)
	if len(productIDs) == 0 {
		return out, nil
	}
	const q = `SELECT product_id::text, related_id::text
		FROM product_relations
		WHERE product_id::text = ANY($1) AND kind = $2
		ORDER BY product_id, position, related_id`
	rows, err := r.db.QueryContext(ctx, q, productIDs, string(kind))
	if err != nil {
		return nil, fmt.Errorf("product_relation_repo: list: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var productID, relatedID string
		if err := rows.Scan(&productID, &relatedID); err != nil {
			return nil, fmt.Errorf("product_relation_repo: list scan: %w", err)
		}
		out[productID] = append(out[productID], relatedID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("product_relation_repo: list rows: %w", err)
	}
	return out, nil
}

// ReplaceRelated swaps the whole list in one transaction. An unknown product
// or related id is a NotFound error and nothing changes.
func (r *ProductRelationRepo) ReplaceRelated(ctx context.Context, productID string, kind catalog.RelationKind, relatedIDs []string) (err error) {
	if !kind.IsValid() {
		return apperror.Validation("invalid relation kind")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("product_relation_repo: begin: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `DELETE FROM product_relations WHERE product_id = $1 AND kind = $2`, productID, string(kind)); err != nil {
		return mapProductRelationError(err)
	}
	for i, relatedID := range relatedIDs {
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO product_relations (product_id, kind, related_id, position) VALUES ($1, $2, $3, $4)`,
			productID, string(kind), relatedID, i); err != nil {
			return mapProductRelationError(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("product_relation_repo: commit: %w", err)
	}
	return nil
}

func mapProductRelationError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return fmt.Errorf("product_relation_repo: write: %w", err)
	}
	switch pgErr.Code {
	case "23503":
		return apperror.NotFound("product not found")
	case "23514", "23505":
		return apperror.Validation("invalid related product list")
	case "22P02":
		return apperror.Validation("invalid product id")
	default:
		return fmt.Errorf("product_relation_repo: write: %w", err)
	}
}
