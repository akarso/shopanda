package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/order"
)

var _ order.GridReader = (*OrderRepo)(nil)

// orderGridColumns is orderSelectColumns qualified with the orders alias o,
// for queries that join other tables.
var orderGridColumns = qualifyColumns("o", orderSelectColumns)

// qualifyColumns prefixes each column of a comma-separated list with a
// table alias.
func qualifyColumns(alias, columns string) string {
	cols := strings.Split(columns, ",")
	for i, c := range cols {
		cols[i] = alias + "." + strings.TrimSpace(c)
	}
	return strings.Join(cols, ", ")
}

const orderGridFrom = ` FROM orders o
	LEFT JOIN customers c ON c.id::text = o.customer_id
	LEFT JOIN payments pay ON pay.order_id = o.id`

// orderGridTotal is the grand total: goods net + shipping + fees + tax
// (order.GrandTotal).
const orderGridTotal = `(o.total_amount + o.shipping_amount + o.fee_amount + COALESCE(o.tax_amount, 0))`

// orderGridWhere is the filter clause and its arguments.
func orderGridWhere(f order.GridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Order); v != "" {
		where = append(where, `o.id::text ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if v := strings.TrimSpace(f.Customer); v != "" {
		p := args.add("%" + escapeLike(v) + "%")
		where = append(where, `(o.contact_email ILIKE `+p+` ESCAPE '\' OR c.email ILIKE `+p+` ESCAPE '\' OR concat_ws(' ', c.first_name, c.last_name) ILIKE `+p+` ESCAPE '\')`)
	}
	if f.Status != "" {
		where = append(where, "o.status = "+args.add(string(f.Status)))
	}
	if f.PaymentStatus != "" {
		where = append(where, "pay.status = "+args.add(f.PaymentStatus))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// ListOrderGrid returns one page of the admin order grid with items
// (PR-1918d).
func (r *OrderRepo) ListOrderGrid(ctx context.Context, f order.GridFilter) ([]order.GridRow, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("order_repo: order grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	orderBy := "o.created_at" + dir
	switch f.Sort {
	case order.SortTotal:
		orderBy = orderGridTotal + dir + ", o.created_at" + dir
	case order.SortStatus:
		orderBy = "o.status" + dir + ", o.created_at" + dir
	}
	q := `SELECT ` + orderGridColumns + `, concat_ws(' ', c.first_name, c.last_name), COALESCE(c.email, ''), COALESCE(pay.status, '')` +
		orderGridFrom + orderGridWhere(f, args) + " ORDER BY " + orderBy + ", o.id" + dir +
		" LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("order_repo: order grid: %w", err)
	}
	defer rows.Close()
	var out []order.GridRow
	var ids []string
	for rows.Next() {
		var row order.GridRow
		o, err := r.hydrateOrder(scanFunc(func(dest ...interface{}) error {
			return rows.Scan(append(dest, &row.CustomerName, &row.CustomerEmail, &row.PaymentStatus)...)
		}))
		if err != nil {
			return nil, fmt.Errorf("order_repo: order grid: scan: %w", err)
		}
		row.Order = *o
		out = append(out, row)
		ids = append(ids, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("order_repo: order grid: rows: %w", err)
	}
	items, err := r.loadItemsBatch(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := out[i].SetItemsFromDB(items[out[i].ID]); err != nil {
			return nil, fmt.Errorf("order_repo: order grid: items: %w", err)
		}
	}
	return out, nil
}

// CountOrderGrid counts the orders the filter matches.
func (r *OrderRepo) CountOrderGrid(ctx context.Context, f order.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+orderGridFrom+orderGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("order_repo: order grid count: %w", err)
	}
	return n, nil
}

// scanFunc adapts a scan function to a row scanner.
type scanFunc func(dest ...interface{}) error

func (f scanFunc) Scan(dest ...interface{}) error { return f(dest...) }
