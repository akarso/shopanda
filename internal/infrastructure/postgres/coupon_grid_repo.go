package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/promotion"
)

var (
	_ promotion.CouponGridReader  = (*CouponRepo)(nil)
	_ promotion.CouponBatchWriter = (*CouponRepo)(nil)
)

// couponGridWhere is the filter clause and its arguments, on coupons
// aliased c.
func couponGridWhere(f promotion.CouponGridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Code); v != "" {
		where = append(where, `c.code ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if f.Active != nil {
		where = append(where, "c.active = "+args.add(*f.Active))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// couponGridOrder is the ORDER BY list: uses ties by created_at, then id.
func couponGridOrder(f promotion.CouponGridFilter) string {
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	if f.Sort == promotion.CouponSortUses {
		return "c.usage_count" + dir + ", c.created_at" + dir + ", c.id" + dir
	}
	return "c.created_at" + dir + ", c.id" + dir
}

// ListCouponGrid returns one page of the admin coupons grid with each
// coupon's promotion name (PR-1918e2).
func (r *CouponRepo) ListCouponGrid(ctx context.Context, f promotion.CouponGridFilter) ([]promotion.CouponGridRow, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("coupon_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	q := `SELECT c.id, c.code, c.promotion_id, c.usage_limit, c.usage_count, c.active, c.created_at, c.updated_at, p.name
		FROM coupons c JOIN promotions p ON p.id = c.promotion_id` + couponGridWhere(f, args) +
		" ORDER BY " + couponGridOrder(f) + " LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.query(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []promotion.CouponGridRow
	for rows.Next() {
		var c promotion.CouponGridRow
		if err := rows.Scan(&c.ID, &c.Code, &c.PromotionID, &c.UsageLimit, &c.UsageCount,
			&c.Active, &c.CreatedAt, &c.UpdatedAt, &c.PromotionName); err != nil {
			return nil, fmt.Errorf("coupon_repo: grid: scan: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("coupon_repo: grid: rows: %w", err)
	}
	return out, nil
}

// CountCouponGrid counts the coupons the filter matches.
func (r *CouponRepo) CountCouponGrid(ctx context.Context, f promotion.CouponGridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.queryRow(ctx, "SELECT COUNT(*) FROM coupons c"+couponGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("coupon_repo: grid count: %w", err)
	}
	return n, nil
}

// SetCouponsActive locks the coupons in id order, refuses unknown ones,
// then sets active on all of them. One transaction (PR-1918e2).
func (r *CouponRepo) SetCouponsActive(ctx context.Context, ids []string, active bool) ([]string, error) {
	return r.couponBatch(ctx, ids, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE coupons SET active = $2, updated_at = $3 WHERE id = ANY($1::uuid[]) AND active <> $2`,
			ids, active, time.Now().UTC())
		return err
	})
}

// DeleteCoupons locks the coupons in id order, refuses unknown ones, then
// deletes all of them. One transaction (PR-1918e2). Orders keep the code
// they were sold with (no foreign key).
func (r *CouponRepo) DeleteCoupons(ctx context.Context, ids []string) ([]string, error) {
	return r.couponBatch(ctx, ids, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM coupons WHERE id = ANY($1::uuid[])`, ids)
		return err
	})
}

// couponBatch runs write in a transaction after locking the coupons; it
// returns their codes in the order of ids.
func (r *CouponRepo) couponBatch(ctx context.Context, ids []string, write func(*sql.Tx) error) ([]string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: batch: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id::text, code FROM coupons WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: batch: lock: %w", err)
	}
	found := make(map[string]string, len(ids))
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			rows.Close()
			return nil, fmt.Errorf("coupon_repo: batch: scan: %w", err)
		}
		found[id] = code
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("coupon_repo: batch: rows: %w", err)
	}
	rows.Close()

	codes := make([]string, 0, len(ids))
	var refused []promotion.CouponBatchRowError
	for _, id := range ids {
		code, ok := found[id]
		if !ok {
			refused = append(refused, promotion.CouponBatchRowError{CouponID: id, Message: "coupon not found"})
			continue
		}
		codes = append(codes, code)
	}
	if len(refused) > 0 {
		return nil, &promotion.CouponBatchRefusedError{Rows: refused}
	}
	if err := write(tx); err != nil {
		return nil, fmt.Errorf("coupon_repo: batch: write: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("coupon_repo: batch: commit: %w", err)
	}
	return codes, nil
}
