package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

// Compile-time checks that StockRepo implements the inventory ports.
var (
	_ inventory.StockRepository = (*StockRepo)(nil)
	_ inventory.HeldStockWriter = (*StockRepo)(nil)
)

// StockRepo implements inventory.StockRepository using PostgreSQL.
type StockRepo struct {
	db *sql.DB
	tx *sql.Tx
}

// NewStockRepo returns a new StockRepo backed by db.
func NewStockRepo(db *sql.DB) (*StockRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewStockRepo: nil *sql.DB")
	}
	return &StockRepo{db: db}, nil
}

// WithTx returns a repo bound to the given transaction.
func (r *StockRepo) WithTx(tx *sql.Tx) inventory.StockRepository {
	return &StockRepo{db: r.db, tx: tx}
}

// GetStock returns the stock entry for a variant.
// Returns a zero-quantity entry when no record exists.
func (r *StockRepo) GetStock(ctx context.Context, variantID string) (inventory.StockEntry, error) {
	return r.getStock(ctx, variantID, false)
}

// GetStockForUpdate locks the stock row and returns its quantity.
// The repo must be bound to a transaction via WithTx. A missing row is a
// zero-quantity entry, matching GetStock; that absence is not locked.
func (r *StockRepo) GetStockForUpdate(ctx context.Context, variantID string) (inventory.StockEntry, error) {
	if r.tx == nil {
		return inventory.StockEntry{}, fmt.Errorf("stock_repo: get stock for update: transaction required")
	}
	return r.getStock(ctx, variantID, true)
}

func (r *StockRepo) getStock(ctx context.Context, variantID string, forUpdate bool) (inventory.StockEntry, error) {
	if variantID == "" {
		return inventory.StockEntry{}, fmt.Errorf("stock_repo: get stock: empty variantID")
	}
	q := `SELECT variant_id, quantity, updated_at FROM stock WHERE variant_id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}

	var s inventory.StockEntry
	err := r.queryRow(ctx, q, variantID).Scan(
		&s.VariantID, &s.Quantity, &s.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return inventory.StockEntry{
			VariantID: variantID,
			Quantity:  0,
			UpdatedAt: time.Time{},
		}, nil
	}
	if err != nil {
		return inventory.StockEntry{}, fmt.Errorf("stock_repo: get stock: %w", err)
	}
	return s, nil
}

// GetStocks returns stock rows for variantIDs keyed by variant ID.
// IDs with no row are omitted; callers treat a missing key as quantity 0.
// Empty or duplicate ids are ignored. Duplicate ids are read once.
func (r *StockRepo) GetStocks(ctx context.Context, variantIDs []string) (map[string]inventory.StockEntry, error) {
	ids := make([]string, 0, len(variantIDs))
	seen := make(map[string]struct{}, len(variantIDs))
	for _, id := range variantIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	out := make(map[string]inventory.StockEntry, len(ids))
	if len(ids) == 0 {
		return out, nil
	}

	const q = `SELECT variant_id, quantity, updated_at FROM stock WHERE variant_id = ANY($1)`
	rows, err := r.query(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("stock_repo: get stocks: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var s inventory.StockEntry
		if err := rows.Scan(&s.VariantID, &s.Quantity, &s.UpdatedAt); err != nil {
			return nil, fmt.Errorf("stock_repo: get stocks: scan: %w", err)
		}
		out[s.VariantID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stock_repo: get stocks: rows: %w", err)
	}
	return out, nil
}

// SetStock upserts the stock quantity for a variant.
func (r *StockRepo) SetStock(ctx context.Context, entry *inventory.StockEntry) error {
	if entry == nil {
		return fmt.Errorf("stock_repo: set stock: entry must not be nil")
	}
	const q = `INSERT INTO stock (variant_id, quantity, updated_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (variant_id) DO UPDATE
		SET quantity = EXCLUDED.quantity,
		    updated_at = EXCLUDED.updated_at`

	_, err := r.exec(ctx, q,
		entry.VariantID, entry.Quantity, entry.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("stock_repo: set stock: %w", err)
	}
	return nil
}

// SetStocks upserts stock quantities for multiple variants in one statement.
func (r *StockRepo) SetStocks(ctx context.Context, entries []inventory.StockEntry) error {
	if len(entries) == 0 {
		return nil
	}
	byVariantID := make(map[string]inventory.StockEntry, len(entries))
	for _, entry := range entries {
		byVariantID[entry.VariantID] = entry
	}

	variantIDs := make([]string, 0, len(byVariantID))
	quantities := make([]int, 0, len(byVariantID))
	updatedAts := make([]time.Time, 0, len(byVariantID))
	for _, entry := range byVariantID {
		variantIDs = append(variantIDs, entry.VariantID)
		quantities = append(quantities, entry.Quantity)
		updatedAts = append(updatedAts, entry.UpdatedAt)
	}

	const q = `INSERT INTO stock (variant_id, quantity, updated_at)
		SELECT variant_id, quantity, updated_at
		FROM UNNEST($1::text[], $2::int[], $3::timestamptz[])
			AS t(variant_id, quantity, updated_at)
		ON CONFLICT (variant_id) DO UPDATE
		SET quantity = EXCLUDED.quantity,
		    updated_at = EXCLUDED.updated_at`

	_, err := r.exec(ctx, q, variantIDs, quantities, updatedAts)
	if err != nil {
		return fmt.Errorf("stock_repo: set stocks: %w", err)
	}
	return nil
}

// SetStocksNetOfHolds stores each entered number of units not yet sold as
// stock.quantity = max(0, entered - held), where held is the sum of the
// variant's active reservations, expired or not (D4). The repo must be bound
// to a transaction: the stock rows are created if missing and locked in
// variant order before the holds are read, so a concurrent reserve waits and
// a concurrent release adds its units back after this write. A duplicate
// variant keeps its last entry. Results are in variant order.
func (r *StockRepo) SetStocksNetOfHolds(ctx context.Context, entries []inventory.StockEntry) ([]inventory.HeldStockSet, error) {
	if r.tx == nil {
		return nil, fmt.Errorf("stock_repo: set stocks net of holds: transaction required")
	}
	if len(entries) == 0 {
		return nil, nil
	}
	byVariantID := make(map[string]inventory.StockEntry, len(entries))
	for _, entry := range entries {
		if entry.VariantID == "" {
			return nil, fmt.Errorf("stock_repo: set stocks net of holds: empty variantID")
		}
		byVariantID[entry.VariantID] = entry
	}
	ids := make([]string, 0, len(byVariantID))
	for vid := range byVariantID {
		ids = append(ids, vid)
	}
	sort.Strings(ids)
	now := time.Now().UTC()

	const create = `INSERT INTO stock (variant_id, quantity, updated_at)
		SELECT variant_id, 0, $2 FROM UNNEST($1::uuid[]) AS t(variant_id)
		ORDER BY variant_id
		ON CONFLICT (variant_id) DO NOTHING`
	if _, err := r.tx.ExecContext(ctx, create, ids, now); err != nil {
		return nil, fmt.Errorf("stock_repo: set stocks net of holds: create rows: %w", err)
	}

	const lock = `SELECT variant_id, quantity FROM stock
		WHERE variant_id = ANY($1::uuid[])
		ORDER BY variant_id
		FOR UPDATE`
	before, err := scanVariantInts(r.tx.QueryContext(ctx, lock, ids))
	if err != nil {
		return nil, fmt.Errorf("stock_repo: set stocks net of holds: lock rows: %w", err)
	}

	const heldQ = `SELECT variant_id, SUM(quantity)::int FROM reservations
		WHERE variant_id = ANY($1::uuid[]) AND status = 'active'
		GROUP BY variant_id`
	held, err := scanVariantInts(r.tx.QueryContext(ctx, heldQ, ids))
	if err != nil {
		return nil, fmt.Errorf("stock_repo: set stocks net of holds: read holds: %w", err)
	}

	out := make([]inventory.HeldStockSet, 0, len(ids))
	quantities := make([]int, 0, len(ids))
	for _, vid := range ids {
		entered := byVariantID[vid].Quantity
		set := inventory.HeldStockSet{
			VariantID: vid,
			Entered:   entered,
			Held:      held[vid],
			Before:    before[vid],
			Quantity:  inventory.NetOfHolds(entered, held[vid]),
		}
		out = append(out, set)
		quantities = append(quantities, set.Quantity)
	}

	const upd = `UPDATE stock s SET quantity = t.quantity, updated_at = $3
		FROM UNNEST($1::uuid[], $2::int[]) AS t(variant_id, quantity)
		WHERE s.variant_id = t.variant_id`
	if _, err := r.tx.ExecContext(ctx, upd, ids, quantities, now); err != nil {
		return nil, fmt.Errorf("stock_repo: set stocks net of holds: update: %w", err)
	}
	return out, nil
}

// scanVariantInts reads (variant_id, int) rows into a map.
func scanVariantInts(rows *sql.Rows, err error) (map[string]int, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var vid string
		var n int
		if err := rows.Scan(&vid, &n); err != nil {
			return nil, err
		}
		out[vid] = n
	}
	return out, rows.Err()
}

// ListStock returns a page of stock entries ordered by variant_id.
func (r *StockRepo) ListStock(ctx context.Context, offset, limit int) ([]inventory.StockEntry, error) {
	if offset < 0 {
		return nil, fmt.Errorf("stock_repo: list stock: negative offset")
	}
	if limit <= 0 {
		return nil, fmt.Errorf("stock_repo: list stock: non-positive limit")
	}
	if limit > 100 {
		limit = 100
	}

	const q = `SELECT variant_id, quantity, updated_at FROM stock ORDER BY variant_id LIMIT $1 OFFSET $2`

	rows, err := r.query(ctx, q, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("stock_repo: list stock: %w", err)
	}
	defer rows.Close()

	var entries []inventory.StockEntry
	for rows.Next() {
		var s inventory.StockEntry
		if err := rows.Scan(&s.VariantID, &s.Quantity, &s.UpdatedAt); err != nil {
			return nil, fmt.Errorf("stock_repo: list stock: scan: %w", err)
		}
		entries = append(entries, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stock_repo: list stock: rows: %w", err)
	}
	return entries, nil
}

// ListInventory returns a paginated admin inventory view for all variants.
// Quantity is stock plus all active holds (expired or not, as release adds
// them back), so Available() is the stored sellable quantity (D4).
func (r *StockRepo) ListInventory(ctx context.Context, offset, limit int, search string) ([]inventory.InventoryListItem, error) {
	if offset < 0 {
		return nil, fmt.Errorf("stock_repo: list inventory: negative offset")
	}
	if limit <= 0 {
		return nil, fmt.Errorf("stock_repo: list inventory: non-positive limit")
	}
	if limit > 100 {
		limit = 100
	}

	search = strings.TrimSpace(search)
	pattern := ""
	if search != "" {
		pattern = "%" + search + "%"
	}

	const inventorySelect = `
		SELECT
			v.id,
			v.product_id,
			v.sku,
			p.name,
			COALESCE(v.name, ''),
			COALESCE(s.quantity, 0) + COALESCE(reserved.reserved_qty, 0),
			COALESCE(reserved.reserved_qty, 0),
			s.updated_at
		FROM variants v
		INNER JOIN products p ON p.id = v.product_id
		LEFT JOIN stock s ON s.variant_id = v.id
		LEFT JOIN LATERAL (
			SELECT COALESCE(SUM(r.quantity), 0) AS reserved_qty
			FROM reservations r
			WHERE r.variant_id = v.id
			  AND r.status = 'active'
		) reserved ON TRUE`

	const q = inventorySelect + `
		WHERE ($3 = '' OR v.sku ILIKE $4 OR COALESCE(v.name, '') ILIKE $4 OR p.name ILIKE $4)
		ORDER BY v.sku
		LIMIT $1 OFFSET $2`

	rows, err := r.query(ctx, q, limit, offset, search, pattern)
	if err != nil {
		return nil, fmt.Errorf("stock_repo: list inventory: %w", err)
	}
	defer rows.Close()

	var items []inventory.InventoryListItem
	for rows.Next() {
		item, err := scanInventoryListItem(rows)
		if err != nil {
			return nil, fmt.Errorf("stock_repo: list inventory: scan: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stock_repo: list inventory: rows: %w", err)
	}
	return items, nil
}

type inventoryRowScanner interface {
	Scan(dest ...interface{}) error
}

func scanInventoryListItem(row inventoryRowScanner) (inventory.InventoryListItem, error) {
	var item inventory.InventoryListItem
	var updatedAt sql.NullTime
	if err := row.Scan(
		&item.VariantID,
		&item.ProductID,
		&item.SKU,
		&item.ProductName,
		&item.VariantName,
		&item.Quantity,
		&item.Reserved,
		&updatedAt,
	); err != nil {
		return inventory.InventoryListItem{}, err
	}
	if updatedAt.Valid {
		item.UpdatedAt = updatedAt.Time
	}
	return item, nil
}

// GetInventoryItem returns the admin inventory view for a single variant.
func (r *StockRepo) GetInventoryItem(ctx context.Context, variantID string) (inventory.InventoryListItem, error) {
	if variantID == "" {
		return inventory.InventoryListItem{}, fmt.Errorf("stock_repo: get inventory item: empty variantID")
	}

	const q = `
		SELECT
			v.id,
			v.product_id,
			v.sku,
			p.name,
			COALESCE(v.name, ''),
			COALESCE(s.quantity, 0) + COALESCE(reserved.reserved_qty, 0),
			COALESCE(reserved.reserved_qty, 0),
			s.updated_at
		FROM variants v
		INNER JOIN products p ON p.id = v.product_id
		LEFT JOIN stock s ON s.variant_id = v.id
		LEFT JOIN LATERAL (
			SELECT COALESCE(SUM(r.quantity), 0) AS reserved_qty
			FROM reservations r
			WHERE r.variant_id = v.id
			  AND r.status = 'active'
		) reserved ON TRUE
		WHERE v.id = $1`

	row := r.queryRow(ctx, q, variantID)
	item, err := scanInventoryListItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return inventory.InventoryListItem{}, fmt.Errorf("stock_repo: variant %q not found", variantID)
	}
	if err != nil {
		return inventory.InventoryListItem{}, fmt.Errorf("stock_repo: get inventory item: %w", err)
	}
	return item, nil
}

func (r *StockRepo) queryRow(ctx context.Context, q string, args ...interface{}) *sql.Row {
	if r.tx != nil {
		return r.tx.QueryRowContext(ctx, q, args...)
	}
	return r.db.QueryRowContext(ctx, q, args...)
}

func (r *StockRepo) query(ctx context.Context, q string, args ...interface{}) (*sql.Rows, error) {
	if r.tx != nil {
		return r.tx.QueryContext(ctx, q, args...)
	}
	return r.db.QueryContext(ctx, q, args...)
}

func (r *StockRepo) exec(ctx context.Context, q string, args ...interface{}) (sql.Result, error) {
	if r.tx != nil {
		return r.tx.ExecContext(ctx, q, args...)
	}
	return r.db.ExecContext(ctx, q, args...)
}
