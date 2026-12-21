package postgres

import (
	"context"
	"fmt"
	"strings"

	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
)

var _ domainReturns.GridReader = (*ReturnRepo)(nil)

var returnGridColumns = qualifyColumns("r", returnCols)

const returnGridFrom = ` FROM order_returns r
	JOIN orders o ON o.id = r.order_id
	LEFT JOIN customers c ON c.id::text = r.customer_id`

// returnGridWhere is the filter clause and its arguments.
func returnGridWhere(f domainReturns.GridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Order); v != "" {
		where = append(where, `r.order_id::text ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if v := strings.TrimSpace(f.Customer); v != "" {
		p := args.add("%" + escapeLike(v) + "%")
		where = append(where, `(o.contact_email ILIKE `+p+` ESCAPE '\' OR c.email ILIKE `+p+` ESCAPE '\')`)
	}
	if f.Status != "" {
		where = append(where, "r.status = "+args.add(string(f.Status)))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// ListReturnGrid returns one page of the admin returns grid with items
// (PR-1918d2).
func (r *ReturnRepo) ListReturnGrid(ctx context.Context, f domainReturns.GridFilter) ([]domainReturns.GridRow, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("return_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	dir := " DESC"
	if f.Oldest {
		dir = " ASC"
	}
	q := `SELECT ` + returnGridColumns + `, COALESCE(c.email, o.contact_email)` +
		returnGridFrom + returnGridWhere(f, args) + " ORDER BY r.created_at" + dir + ", r.id" + dir +
		" LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.query(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("return_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []domainReturns.GridRow
	var ids []string
	for rows.Next() {
		var email string
		ret, err := hydrateReturn(scanFunc(func(dest ...interface{}) error {
			return rows.Scan(append(dest, &email)...)
		}))
		if err != nil {
			return nil, fmt.Errorf("return_repo: grid: scan: %w", err)
		}
		out = append(out, domainReturns.GridRow{Return: *ret, CustomerEmail: email})
		ids = append(ids, ret.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("return_repo: grid: rows: %w", err)
	}
	items, err := r.loadItemsBatch(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := out[i].SetItemsFromDB(items[out[i].ID]); err != nil {
			return nil, fmt.Errorf("return_repo: grid: items: %w", err)
		}
	}
	return out, nil
}

// CountReturnGrid counts the returns the filter matches.
func (r *ReturnRepo) CountReturnGrid(ctx context.Context, f domainReturns.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.queryRow(ctx, "SELECT COUNT(*)"+returnGridFrom+returnGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("return_repo: grid count: %w", err)
	}
	return n, nil
}
