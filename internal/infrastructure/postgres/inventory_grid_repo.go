package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

var (
	_ inventory.InventoryGridReader = (*StockRepo)(nil)
	_ inventory.StockBatchWriter    = (*InventoryBatchRepo)(nil)
)

// inventoryGridInner is one row per variant with the admin numbers: on hand
// (stock plus held units), reserved (held units) and available (stock),
// and whether the product's stock is tracked (PR-1982b). The first %s is the
// untracked expression, the second the text filter clause.
var inventoryGridInner = `SELECT v.id AS variant_id, v.product_id, v.sku, p.name AS product_name,
		COALESCE(v.name, '') AS variant_name,
		COALESCE(s.quantity, 0) + COALESCE(h.held, 0) AS on_hand,
		COALESCE(h.held, 0) AS reserved,
		COALESCE(s.quantity, 0) AS available,
		s.updated_at,
		%s AS untracked
	FROM variants v
	INNER JOIN products p ON p.id = v.product_id
	LEFT JOIN stock s ON s.variant_id = v.id
	LEFT JOIN (SELECT variant_id, SUM(quantity)::int AS held FROM reservations
		WHERE status = 'active' GROUP BY variant_id) h ON h.variant_id = v.id%s`

// gridArgs collects query arguments and names their placeholders.
type gridArgs struct {
	vals []interface{}
}

func (a *gridArgs) add(v interface{}) string {
	a.vals = append(a.vals, v)
	return fmt.Sprintf("$%d", len(a.vals))
}

// inventoryGridQuery builds the filtered grid query (without ORDER BY and
// paging); its arguments go into args.
func inventoryGridQuery(f inventory.InventoryGridFilter, columns string, args *gridArgs) string {
	next := args.add
	like := func(s string) string { return next("%" + escapeLike(strings.TrimSpace(s)) + "%") }
	var text []string
	if strings.TrimSpace(f.Search) != "" {
		p := like(f.Search)
		text = append(text, fmt.Sprintf(`(v.sku ILIKE %[1]s ESCAPE '\' OR p.name ILIKE %[1]s ESCAPE '\' OR v.name ILIKE %[1]s ESCAPE '\')`, p))
	}
	if strings.TrimSpace(f.SKU) != "" {
		text = append(text, fmt.Sprintf(`v.sku ILIKE %s ESCAPE '\'`, like(f.SKU)))
	}
	if strings.TrimSpace(f.Product) != "" {
		p := like(f.Product)
		text = append(text, fmt.Sprintf(`(p.name ILIKE %[1]s ESCAPE '\' OR v.name ILIKE %[1]s ESCAPE '\')`, p))
	}
	where := ""
	if len(text) > 0 {
		where = " WHERE " + strings.Join(text, " AND ")
	}
	q := "SELECT " + columns + " FROM (" + fmt.Sprintf(inventoryGridInner, variantStockUntrackedSQL("p"), where) + ") g"
	switch f.Status {
	case inventory.StockStatusBackorder:
		q += " WHERE NOT g.untracked AND g.available < 0"
	case inventory.StockStatusOut:
		q += " WHERE NOT g.untracked AND g.available = 0"
	case inventory.StockStatusLow:
		q += " WHERE NOT g.untracked AND g.available > 0 AND g.available < " + next(f.LowThreshold)
	case inventory.StockStatusInStock:
		q += " WHERE NOT g.untracked AND g.available >= " + next(f.LowThreshold)
	case inventory.StockStatusUntracked:
		q += " WHERE g.untracked"
	}
	return q
}

// ListInventoryGrid returns one page of the admin inventory grid.
func (r *StockRepo) ListInventoryGrid(ctx context.Context, f inventory.InventoryGridFilter) ([]inventory.InventoryListItem, error) {
	if f.Offset < 0 {
		return nil, fmt.Errorf("stock_repo: inventory grid: negative offset")
	}
	if f.Limit <= 0 || f.Limit > inventory.MaxStockBatchRows {
		return nil, fmt.Errorf("stock_repo: inventory grid: limit must be 1..%d", inventory.MaxStockBatchRows)
	}
	args := &gridArgs{}
	next := args.add
	q := inventoryGridQuery(f, "g.variant_id, g.product_id, g.sku, g.product_name, g.variant_name, g.on_hand, g.reserved, g.updated_at, g.untracked", args)
	var order string
	switch f.Sort {
	case inventory.SortProduct:
		order = "g.product_name"
	case inventory.SortVariant:
		order = "g.variant_name"
	case inventory.SortOnHand:
		order = "g.on_hand"
	case inventory.SortReserved:
		order = "g.reserved"
	case inventory.SortAvailable:
		order = "g.available"
	case inventory.SortStatus:
		order = "CASE WHEN g.untracked THEN 4 WHEN g.available < 0 THEN 0 WHEN g.available = 0 THEN 1 WHEN g.available < " + next(f.LowThreshold) + " THEN 2 ELSE 3 END"
	default:
		order = "g.sku"
	}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	q += " ORDER BY " + order + dir + ", g.variant_id" + dir + " LIMIT " + next(f.Limit) + " OFFSET " + next(f.Offset)
	rows, err := r.query(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("stock_repo: inventory grid: %w", err)
	}
	defer rows.Close()
	var out []inventory.InventoryListItem
	for rows.Next() {
		var untracked bool
		item, err := scanInventoryListItem(withTrailingScan{rows, &untracked})
		if err != nil {
			return nil, fmt.Errorf("stock_repo: inventory grid: scan: %w", err)
		}
		item.Untracked = untracked
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stock_repo: inventory grid: rows: %w", err)
	}
	return out, nil
}

// withTrailingScan adds destinations after the ones the wrapped scan names,
// so a query with extra trailing columns reuses scanInventoryListItem.
type withTrailingScan struct {
	row   inventoryRowScanner
	extra interface{}
}

func (w withTrailingScan) Scan(dest ...interface{}) error {
	return w.row.Scan(append(dest, w.extra)...)
}

// CountInventoryGrid counts the rows the filter matches.
func (r *StockRepo) CountInventoryGrid(ctx context.Context, f inventory.InventoryGridFilter) (int, error) {
	args := &gridArgs{}
	q := inventoryGridQuery(f, "COUNT(*)", args)
	var n int
	if err := r.queryRow(ctx, q, args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("stock_repo: inventory grid count: %w", err)
	}
	return n, nil
}

// InventoryBatchRepo writes the Inventory grid's batch save (PR-1972c).
type InventoryBatchRepo struct {
	db    *sql.DB
	stock *StockRepo
}

// NewInventoryBatchRepo returns an InventoryBatchRepo backed by db.
func NewInventoryBatchRepo(db *sql.DB) (*InventoryBatchRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewInventoryBatchRepo: nil *sql.DB")
	}
	return &InventoryBatchRepo{db: db, stock: &StockRepo{db: db}}, nil
}

// WriteStockBatch locks the rows' products (refusing unknown variants and
// dynamic-stock bundles), sets each stock net of holds, and refuses any row
// whose on hand under the lock is not the one the page showed. Any refusal
// rolls the whole batch back. One transaction.
func (r *InventoryBatchRepo) WriteStockBatch(ctx context.Context, rows []inventory.StockBatchRow) ([]inventory.StockBatchWritten, error) {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.VariantID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("inventory_batch_repo: begin: %w", err)
	}
	defer tx.Rollback()

	// Same lock as the single adjust (products row FOR UPDATE), taken in
	// product id order so two batches cannot deadlock.
	lockRows, err := tx.QueryContext(ctx, `SELECT v.id, v.product_id, v.sku, p.type, p.stock_mode
		FROM variants v INNER JOIN products p ON p.id = v.product_id
		WHERE v.id = ANY($1)
		ORDER BY p.id
		FOR UPDATE OF p`, ids)
	if err != nil {
		return nil, fmt.Errorf("inventory_batch_repo: lock products: %w", err)
	}
	type owner struct {
		productID, sku, refusal string
	}
	owners := make(map[string]owner, len(ids))
	for lockRows.Next() {
		var vid, pid, sku, typ, mode string
		if err := lockRows.Scan(&vid, &pid, &sku, &typ, &mode); err != nil {
			lockRows.Close()
			return nil, fmt.Errorf("inventory_batch_repo: scan lock: %w", err)
		}
		o := owner{productID: pid, sku: sku}
		if catalog.Type(typ) == catalog.TypeBundle && catalog.StockMode(mode) == catalog.StockModeDynamic {
			o.refusal = catalog.DynamicBundleStockRejectedMessage
		}
		owners[vid] = o
	}
	if err := lockRows.Err(); err != nil {
		lockRows.Close()
		return nil, fmt.Errorf("inventory_batch_repo: lock rows: %w", err)
	}
	lockRows.Close()

	var refused []inventory.StockBatchRowError
	for _, row := range rows {
		o, ok := owners[row.VariantID]
		switch {
		case !ok:
			refused = append(refused, inventory.StockBatchRowError{VariantID: row.VariantID, Message: "variant not found"})
		case o.refusal != "":
			refused = append(refused, inventory.StockBatchRowError{VariantID: row.VariantID, Message: o.refusal})
		}
	}
	if len(refused) > 0 {
		return nil, &inventory.StockBatchRefusedError{Rows: refused}
	}

	entries := make([]inventory.StockEntry, 0, len(rows))
	for _, row := range rows {
		entry, err := inventory.NewStockEntry(row.VariantID, row.OnHand)
		if err != nil {
			return nil, fmt.Errorf("inventory_batch_repo: entry: %w", err)
		}
		entries = append(entries, entry)
	}
	writer, ok := r.stock.WithTx(tx).(inventory.HeldStockWriter)
	if !ok {
		return nil, fmt.Errorf("inventory_batch_repo: stock repository cannot set stock net of holds")
	}
	sets, err := writer.SetStocksNetOfHolds(ctx, entries)
	if err != nil {
		return nil, fmt.Errorf("inventory_batch_repo: set stock: %w", err)
	}
	byID := make(map[string]inventory.HeldStockSet, len(sets))
	for _, set := range sets {
		byID[set.VariantID] = set
	}
	out := make([]inventory.StockBatchWritten, 0, len(rows))
	for _, row := range rows {
		set := byID[row.VariantID]
		if current := set.Before + set.Held; current != row.ExpectedOnHand {
			c := current
			refused = append(refused, inventory.StockBatchRowError{
				VariantID:     row.VariantID,
				Message:       fmt.Sprintf("on hand changed to %d since the page was loaded", current),
				CurrentOnHand: &c,
			})
			continue
		}
		out = append(out, inventory.StockBatchWritten{ProductID: owners[row.VariantID].productID, SKU: owners[row.VariantID].sku, Set: set})
	}
	if len(refused) > 0 {
		return nil, &inventory.StockBatchRefusedError{Rows: refused}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("inventory_batch_repo: commit: %w", err)
	}
	return out, nil
}
