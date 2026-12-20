package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/payment"
)

var _ payment.GridReader = (*PaymentRepo)(nil)

// paymentGridWhere is the filter clause and its arguments.
func paymentGridWhere(f payment.GridFilter, args *gridArgs) string {
	var where []string
	for _, t := range []struct {
		col, v string
	}{{"order_id::text", f.Order}, {"provider_ref", f.ProviderRef}, {"method", f.Method}} {
		if v := strings.TrimSpace(t.v); v != "" {
			where = append(where, t.col+` ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
		}
	}
	if f.Status != "" {
		where = append(where, "status = "+args.add(string(f.Status)))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// ListPaymentGrid returns one page of the admin transactions grid
// (PR-1918d3).
func (r *PaymentRepo) ListPaymentGrid(ctx context.Context, f payment.GridFilter) ([]payment.Payment, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("payment_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	orderBy := "created_at" + dir
	if f.Sort == payment.SortAmount {
		orderBy = "amount" + dir + ", created_at" + dir
	}
	q := `SELECT ` + paymentColumns + ` FROM payments` + paymentGridWhere(f, args) +
		" ORDER BY " + orderBy + ", id" + dir + " LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("payment_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []payment.Payment
	for rows.Next() {
		p, err := hydratePaymentFromScanner(rows)
		if err != nil {
			return nil, fmt.Errorf("payment_repo: grid: scan: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("payment_repo: grid: rows: %w", err)
	}
	return out, nil
}

// CountPaymentGrid counts the payments the filter matches.
func (r *PaymentRepo) CountPaymentGrid(ctx context.Context, f payment.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM payments"+paymentGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("payment_repo: grid count: %w", err)
	}
	return n, nil
}
