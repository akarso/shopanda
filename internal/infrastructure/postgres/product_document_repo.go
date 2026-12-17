package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

var _ catalog.ProductDocumentRepository = (*ProductDocumentRepo)(nil)

// ProductDocumentRepo stores a product's ordered documents (PR-1962c2).
type ProductDocumentRepo struct {
	db *sql.DB
}

// NewProductDocumentRepo returns a repo backed by db.
func NewProductDocumentRepo(db *sql.DB) (*ProductDocumentRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewProductDocumentRepo: nil *sql.DB")
	}
	return &ProductDocumentRepo{db: db}, nil
}

// ListDocuments returns the documents of productID in position order.
func (r *ProductDocumentRepo) ListDocuments(ctx context.Context, productID string) ([]catalog.ProductDocument, error) {
	const q = `SELECT asset_id, title, titles FROM product_documents
		WHERE product_id::text = $1
		ORDER BY position, asset_id`
	rows, err := r.db.QueryContext(ctx, q, productID)
	if err != nil {
		return nil, fmt.Errorf("product_document_repo: list: %w", err)
	}
	defer rows.Close()
	out := []catalog.ProductDocument{}
	for rows.Next() {
		var d catalog.ProductDocument
		var titles []byte
		if err := rows.Scan(&d.AssetID, &d.Title, &titles); err != nil {
			return nil, fmt.Errorf("product_document_repo: list scan: %w", err)
		}
		if err := json.Unmarshal(titles, &d.Titles); err != nil {
			return nil, fmt.Errorf("product_document_repo: titles: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("product_document_repo: list rows: %w", err)
	}
	return out, nil
}

// ReplaceDocuments swaps the whole list in one transaction. An unknown
// product or file is a NotFound error and nothing changes.
func (r *ProductDocumentRepo) ReplaceDocuments(ctx context.Context, productID string, docs []catalog.ProductDocument) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("product_document_repo: begin: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `DELETE FROM product_documents WHERE product_id = $1`, productID); err != nil {
		return mapProductDocumentError(err)
	}
	for i, d := range docs {
		titles := d.Titles
		if titles == nil {
			titles = map[string]string{}
		}
		var raw []byte
		if raw, err = json.Marshal(titles); err != nil {
			return fmt.Errorf("product_document_repo: titles: %w", err)
		}
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO product_documents (product_id, asset_id, position, title, titles) VALUES ($1, $2, $3, $4, $5)`,
			productID, d.AssetID, i, d.Title, raw); err != nil {
			return mapProductDocumentError(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("product_document_repo: commit: %w", err)
	}
	return nil
}

func mapProductDocumentError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return fmt.Errorf("product_document_repo: write: %w", err)
	}
	switch pgErr.Code {
	case "23503":
		if pgErr.ConstraintName == "product_documents_asset_id_fkey" {
			return apperror.NotFound("media file not found")
		}
		return apperror.NotFound("product not found")
	case "23505":
		return apperror.Validation("a file is listed twice")
	case "22P02":
		return apperror.Validation("invalid product id")
	default:
		return fmt.Errorf("product_document_repo: write: %w", err)
	}
}
