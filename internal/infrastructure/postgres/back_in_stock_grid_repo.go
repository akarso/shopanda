package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/id"
)

var (
	_ inventory.BackInStockGrid         = (*BackInStockRepo)(nil)
	_ inventory.BackInStockUnsubscriber = (*BackInStockRepo)(nil)
)

const backInStockGridFrom = ` FROM back_in_stock_subscriptions s
	JOIN products p ON p.id = s.product_id
	LEFT JOIN customers c ON c.id = s.customer_id`

// backInStockGridWhere is the filter clause and its arguments. An id that
// is not a UUID matches nothing. ESCAPE '\' is Postgres's default; it is
// spelled out as in the other grid filters.
func backInStockGridWhere(f inventory.BackInStockListFilter, args *gridArgs) string {
	var where []string
	like := func(v string) string { return args.add("%" + escapeLike(v) + "%") }
	if f.ProductID != "" {
		if !id.IsUUID(f.ProductID) {
			return " WHERE FALSE"
		}
		where = append(where, "s.product_id = "+args.add(f.ProductID))
	}
	if len(f.IDs) > 0 {
		ids := []string{}
		for _, v := range f.IDs {
			if id.IsUUID(v) {
				ids = append(ids, v)
			}
		}
		// No valid id leaves an empty array, which matches nothing.
		where = append(where, "s.id = ANY("+args.add(ids)+"::uuid[])")
	}
	if f.Status != "" {
		where = append(where, "s.status = "+args.add(string(f.Status)))
	}
	if v := strings.TrimSpace(f.Email); v != "" {
		where = append(where, `s.email ILIKE `+like(v)+` ESCAPE '\'`)
	}
	if v := strings.TrimSpace(f.Customer); v != "" {
		where = append(where, `concat_ws(' ', c.first_name, c.last_name) ILIKE `+like(v)+` ESCAPE '\'`)
	}
	if v := strings.TrimSpace(f.Product); v != "" {
		p := like(v)
		where = append(where, `(p.name ILIKE `+p+` ESCAPE '\' OR EXISTS (SELECT 1 FROM variants v WHERE v.product_id = p.id AND v.sku ILIKE `+p+` ESCAPE '\'))`)
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// ListBackInStock returns sign-ups with their product and linked account's
// name (PR-2114, PR-1918c2).
func (r *BackInStockRepo) ListBackInStock(ctx context.Context, f inventory.BackInStockListFilter) ([]inventory.BackInStockListRow, error) {
	if f.Offset < 0 || f.Limit <= 0 {
		return nil, fmt.Errorf("back_in_stock: list: offset must be >= 0 and limit > 0")
	}
	if f.Limit > maxBackInStockListLimit {
		f.Limit = maxBackInStockListLimit
	}
	args := &gridArgs{}
	dir := " DESC"
	if f.Oldest {
		dir = " ASC"
	}
	q := `SELECT ` + backInStockColumnsAlias("s") + `, p.name, p.slug, concat_ws(' ', c.first_name, c.last_name), s.unsubscribed_at` +
		backInStockGridFrom + backInStockGridWhere(f, args) +
		` ORDER BY s.created_at` + dir + `, s.id` + dir + ` LIMIT ` + args.add(f.Limit) + ` OFFSET ` + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("back_in_stock: list: %w", err)
	}
	defer rows.Close()
	out := []inventory.BackInStockListRow{}
	for rows.Next() {
		var row inventory.BackInStockListRow
		var unsubscribed sql.NullTime
		sub, err := scanBackInStock(func(dest ...interface{}) error {
			return rows.Scan(append(dest, &row.ProductName, &row.ProductSlug, &row.CustomerName, &unsubscribed)...)
		})
		if err != nil {
			return nil, fmt.Errorf("back_in_stock: list scan: %w", err)
		}
		row.BackInStockSubscription = sub
		if unsubscribed.Valid {
			t := unsubscribed.Time
			row.UnsubscribedAt = &t
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("back_in_stock: list rows: %w", err)
	}
	return out, nil
}

// CountBackInStock counts the sign-ups the filter matches.
func (r *BackInStockRepo) CountBackInStock(ctx context.Context, f inventory.BackInStockListFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+backInStockGridFrom+backInStockGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("back_in_stock: count: %w", err)
	}
	return n, nil
}

// UnsubscribeBackInStockBatch locks the sign-ups in id order and
// unsubscribes them all, or refuses the batch when one is unknown or no
// longer open (PR-1918c2). The same transition as the shopper's link.
func (r *BackInStockRepo) UnsubscribeBackInStockBatch(ctx context.Context, ids []string, at time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("back_in_stock: batch unsubscribe: begin: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id, status FROM back_in_stock_subscriptions WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return fmt.Errorf("back_in_stock: batch unsubscribe: lock: %w", err)
	}
	found := make(map[string]inventory.SubscriptionStatus, len(ids))
	for rows.Next() {
		var sid, status string
		if err := rows.Scan(&sid, &status); err != nil {
			rows.Close()
			return fmt.Errorf("back_in_stock: batch unsubscribe: scan: %w", err)
		}
		found[sid] = inventory.SubscriptionStatus(status)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("back_in_stock: batch unsubscribe: rows: %w", err)
	}
	rows.Close()

	var refused []inventory.BackInStockRowError
	for _, sid := range ids {
		status, ok := found[sid]
		switch {
		case !ok:
			refused = append(refused, inventory.BackInStockRowError{SignupID: sid, Message: "sign-up not found"})
		case !status.IsOpen():
			refused = append(refused, inventory.BackInStockRowError{SignupID: sid, Message: "sign-up is " + string(status) + "; only pending or confirmed sign-ups can be unsubscribed"})
		}
	}
	if len(refused) > 0 {
		return &inventory.BackInStockRefusedError{Rows: refused}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE back_in_stock_subscriptions SET status = 'unsubscribed', unsubscribed_at = $2 WHERE id = ANY($1::uuid[])`, ids, at); err != nil {
		return fmt.Errorf("back_in_stock: batch unsubscribe: update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("back_in_stock: batch unsubscribe: commit: %w", err)
	}
	return nil
}
