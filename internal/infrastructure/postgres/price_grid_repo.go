package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/id"
)

var (
	_ pricing.PriceGridReader  = (*PriceGridRepo)(nil)
	_ pricing.PriceBatchWriter = (*PriceGridRepo)(nil)
)

// PriceGridRepo reads the admin Bulk Prices grid and writes its batch save
// (PR-1972b).
type PriceGridRepo struct {
	db      *sql.DB
	prices  *PriceRepo
	history *PriceHistoryRepo
}

// NewPriceGridRepo returns a PriceGridRepo backed by db.
func NewPriceGridRepo(db *sql.DB) (*PriceGridRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewPriceGridRepo: nil *sql.DB")
	}
	return &PriceGridRepo{db: db, prices: &PriceRepo{db: db}, history: &PriceHistoryRepo{db: db}}, nil
}

// priceGridWhere appends the filter terms' arguments to args (the query's
// earlier placeholders) and returns the WHERE clause.
func priceGridWhere(f pricing.PriceGridFilter, args []interface{}) (string, []interface{}) {
	var where []string
	if s := strings.TrimSpace(f.SKU); s != "" {
		args = append(args, "%"+escapeLike(s)+"%")
		where = append(where, fmt.Sprintf(`v.sku ILIKE $%d ESCAPE '\'`, len(args)))
	}
	if s := strings.TrimSpace(f.Product); s != "" {
		args = append(args, "%"+escapeLike(s)+"%")
		where = append(where, fmt.Sprintf(`(p.name ILIKE $%[1]d ESCAPE '\' OR v.name ILIKE $%[1]d ESCAPE '\')`, len(args)))
	}
	if len(where) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

// ListPriceGrid returns one page of variants with the scope's price and,
// for a store without its own row, the global price. One query. The
// fallback join needs no store check: in the global scope a missing own
// row means there is no global row either.
func (r *PriceGridRepo) ListPriceGrid(ctx context.Context, f pricing.PriceGridFilter) ([]pricing.PriceGridRow, error) {
	if f.Offset < 0 {
		return nil, fmt.Errorf("price_grid_repo: negative offset")
	}
	if f.Limit <= 0 || f.Limit > pricing.MaxPriceBatchRows {
		return nil, fmt.Errorf("price_grid_repo: limit must be 1..%d", pricing.MaxPriceBatchRows)
	}
	where, args := priceGridWhere(f, []interface{}{f.Currency, f.StoreID})
	args = append(args, f.Limit, f.Offset)
	q := `SELECT v.id, v.product_id, v.sku, p.name, COALESCE(v.name, ''), sp.amount, gp.amount
		FROM variants v
		INNER JOIN products p ON p.id = v.product_id
		LEFT JOIN prices sp ON sp.variant_id = v.id AND sp.currency = $1 AND sp.store_id = $2
		LEFT JOIN prices gp ON sp.id IS NULL AND gp.variant_id = v.id AND gp.currency = $1 AND gp.store_id = ''` +
		where + fmt.Sprintf(` ORDER BY v.sku, v.id LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("price_grid_repo: list: %w", err)
	}
	defer rows.Close()
	var out []pricing.PriceGridRow
	for rows.Next() {
		var row pricing.PriceGridRow
		var own, global sql.NullInt64
		if err := rows.Scan(&row.VariantID, &row.ProductID, &row.SKU, &row.ProductName, &row.VariantName, &own, &global); err != nil {
			return nil, fmt.Errorf("price_grid_repo: scan: %w", err)
		}
		if own.Valid {
			v := own.Int64
			row.Amount = &v
		}
		if global.Valid {
			v := global.Int64
			row.GlobalFallback = &v
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("price_grid_repo: rows: %w", err)
	}
	return out, nil
}

// CountPriceGrid counts the variants the filter matches.
func (r *PriceGridRepo) CountPriceGrid(ctx context.Context, f pricing.PriceGridFilter) (int, error) {
	where, args := priceGridWhere(f, nil)
	q := `SELECT COUNT(*) FROM variants v INNER JOIN products p ON p.id = v.product_id` + where
	var n int
	if err := r.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("price_grid_repo: count: %w", err)
	}
	return n, nil
}

// WritePriceBatch locks the rows' products, refuses unknown variants,
// grouped products and dynamic-priced bundles (naming every such row), then
// upserts each price and records a history snapshot. One transaction.
func (r *PriceGridRepo) WritePriceBatch(ctx context.Context, storeID, currency string, rows []pricing.PriceBatchRow) ([]pricing.WrittenPrice, error) {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.VariantID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("price_grid_repo: begin: %w", err)
	}
	defer tx.Rollback()

	// Same lock as the single price save (products row FOR UPDATE), taken in
	// product id order so two batches cannot deadlock.
	lockRows, err := tx.QueryContext(ctx, `SELECT v.id, v.product_id, p.type, p.pricing_mode
		FROM variants v INNER JOIN products p ON p.id = v.product_id
		WHERE v.id = ANY($1)
		ORDER BY p.id
		FOR UPDATE OF p`, ids)
	if err != nil {
		return nil, fmt.Errorf("price_grid_repo: lock products: %w", err)
	}
	type owner struct {
		productID string
		refusal   string
	}
	owners := make(map[string]owner, len(ids))
	for lockRows.Next() {
		var vid, pid, typ, mode string
		if err := lockRows.Scan(&vid, &pid, &typ, &mode); err != nil {
			lockRows.Close()
			return nil, fmt.Errorf("price_grid_repo: scan lock: %w", err)
		}
		o := owner{productID: pid}
		switch {
		case catalog.Type(typ) == catalog.TypeGrouped:
			o.refusal = catalog.GroupedPriceRejectedMessage
		case catalog.Type(typ) == catalog.TypeBundle && catalog.PricingMode(mode) == catalog.PricingModeDynamic:
			o.refusal = catalog.DynamicBundlePriceRejectedMessage
		}
		owners[vid] = o
	}
	if err := lockRows.Err(); err != nil {
		lockRows.Close()
		return nil, fmt.Errorf("price_grid_repo: lock rows: %w", err)
	}
	lockRows.Close()

	var refused []pricing.PriceBatchRowError
	for _, row := range rows {
		o, ok := owners[row.VariantID]
		switch {
		case !ok:
			refused = append(refused, pricing.PriceBatchRowError{VariantID: row.VariantID, Message: "variant not found"})
		case o.refusal != "":
			refused = append(refused, pricing.PriceBatchRowError{VariantID: row.VariantID, Message: o.refusal})
		}
	}
	if len(refused) > 0 {
		return nil, &pricing.PriceBatchRefusedError{Rows: refused}
	}

	txPrices := r.prices.WithTx(tx)
	txHistory := r.history.WithTx(tx)
	out := make([]pricing.WrittenPrice, 0, len(rows))
	for _, row := range rows {
		money, err := shared.NewMoney(row.Amount, currency)
		if err != nil {
			return nil, fmt.Errorf("price_grid_repo: money: %w", err)
		}
		price, err := pricing.NewPrice(id.New(), row.VariantID, storeID, money)
		if err != nil {
			return nil, fmt.Errorf("price_grid_repo: price: %w", err)
		}
		if err := txPrices.Upsert(ctx, &price); err != nil {
			return nil, err
		}
		snap, err := pricing.NewPriceSnapshot(id.New(), price.VariantID, price.StoreID, price.Amount)
		if err != nil {
			return nil, fmt.Errorf("price_grid_repo: snapshot: %w", err)
		}
		if err := txHistory.Record(ctx, &snap); err != nil {
			return nil, fmt.Errorf("price_grid_repo: record history: %w", err)
		}
		out = append(out, pricing.WrittenPrice{PriceID: price.ID, VariantID: row.VariantID, ProductID: owners[row.VariantID].productID, Amount: row.Amount})
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("price_grid_repo: commit: %w", err)
	}
	return out, nil
}
