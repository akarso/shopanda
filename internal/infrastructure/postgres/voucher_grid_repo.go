package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/voucher"
)

var _ voucher.GridReader = (*VoucherRepo)(nil)

var voucherGridColumns = qualifyColumns("v", voucherSelectColumns)

const voucherGridFrom = ` FROM vouchers v
	JOIN orders o ON o.id = v.order_id
	LEFT JOIN customers c ON c.id::text = v.customer_id`

// voucherGridBalance is the redemptions left; a void voucher has none.
const voucherGridBalance = `(CASE WHEN v.voided_at IS NOT NULL THEN 0 ELSE v.max_redemptions - v.redeemed_count END)`

// voucherGridWhere is the filter clause and its arguments.
func voucherGridWhere(f voucher.GridFilter, args *gridArgs) string {
	var where []string
	if v := voucher.NormalizeCode(f.Code); v != "" {
		where = append(where, `v.code LIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if v := strings.TrimSpace(f.Email); v != "" {
		p := args.add("%" + escapeLike(v) + "%")
		where = append(where, `(o.contact_email ILIKE `+p+` ESCAPE '\' OR c.email ILIKE `+p+` ESCAPE '\')`)
	}
	switch f.Status {
	case voucher.StatusVoid:
		where = append(where, "v.voided_at IS NOT NULL")
	case voucher.StatusIssued:
		where = append(where, "v.voided_at IS NULL AND v.redeemed_count = 0")
	case voucher.StatusPartiallyRedeemed:
		where = append(where, "v.voided_at IS NULL AND v.redeemed_count > 0 AND v.redeemed_count < v.max_redemptions")
	case voucher.StatusRedeemed:
		where = append(where, "v.voided_at IS NULL AND v.redeemed_count >= v.max_redemptions")
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// voucherGridOrder is the ORDER BY list: balance ties by issued_at, then
// id.
func voucherGridOrder(f voucher.GridFilter) string {
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	if f.Sort == voucher.SortBalance {
		return voucherGridBalance + dir + ", v.issued_at" + dir + ", v.id" + dir
	}
	return "v.issued_at" + dir + ", v.id" + dir
}

// ListVoucherGrid returns one page of the admin vouchers grid with each
// buyer's email (PR-1918e3).
func (r *VoucherRepo) ListVoucherGrid(ctx context.Context, f voucher.GridFilter) ([]voucher.GridRow, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("voucher_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	q := `SELECT ` + voucherGridColumns + `, COALESCE(c.email, o.contact_email, '')` + voucherGridFrom + voucherGridWhere(f, args) +
		" ORDER BY " + voucherGridOrder(f) + " LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.queryer().QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("voucher_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []voucher.GridRow
	for rows.Next() {
		var email string
		v, err := scanVoucher(scanFunc(func(dest ...interface{}) error {
			return rows.Scan(append(dest, &email)...)
		}))
		if err != nil {
			return nil, fmt.Errorf("voucher_repo: grid: scan: %w", err)
		}
		out = append(out, voucher.GridRow{Voucher: *v, Email: email})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("voucher_repo: grid: rows: %w", err)
	}
	return out, nil
}

// CountVoucherGrid counts the vouchers the filter matches.
func (r *VoucherRepo) CountVoucherGrid(ctx context.Context, f voucher.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.queryer().QueryRowContext(ctx, "SELECT COUNT(*)"+voucherGridFrom+voucherGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("voucher_repo: grid count: %w", err)
	}
	return n, nil
}
