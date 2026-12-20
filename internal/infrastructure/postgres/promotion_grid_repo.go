package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/promotion"
)

var (
	_ promotion.GridReader   = (*PromotionRepo)(nil)
	_ promotion.ActiveWriter = (*PromotionRepo)(nil)
)

const promotionGridColumns = `id, name, type, priority, active, start_at, end_at,
	conditions, actions, coupon_bound, created_at, updated_at`

// promotionGridWhere is the filter clause and its arguments.
func promotionGridWhere(f promotion.GridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Name); v != "" {
		where = append(where, `name ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if f.Active != nil {
		where = append(where, "active = "+args.add(*f.Active))
	}
	if f.Window != "" {
		now := args.add(f.Now.UTC())
		switch f.Window {
		case promotion.WindowCurrent:
			where = append(where, "(start_at IS NULL OR start_at <= "+now+") AND (end_at IS NULL OR end_at >= "+now+")")
		case promotion.WindowScheduled:
			where = append(where, "start_at > "+now)
		case promotion.WindowExpired:
			where = append(where, "end_at < "+now)
		}
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// promotionGridOrder is the ORDER BY list: a missing start is the
// earliest, a missing end the latest (Postgres's own NULL placement
// for end_at, so only start_at names it); ties by id.
func promotionGridOrder(f promotion.GridFilter) string {
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	var col string
	switch f.Sort {
	case promotion.SortName:
		col = "lower(name)" + dir
	case promotion.SortStartAt:
		nulls := " NULLS FIRST"
		if f.Desc {
			nulls = " NULLS LAST"
		}
		col = "start_at" + dir + nulls
	case promotion.SortEndAt:
		col = "end_at" + dir
	default:
		col = "created_at" + dir
	}
	return col + ", id" + dir
}

// ListPromotionGrid returns one page of the admin promotions grid.
func (r *PromotionRepo) ListPromotionGrid(ctx context.Context, f promotion.GridFilter) ([]promotion.Promotion, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("promotion_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	q := `SELECT ` + promotionGridColumns + ` FROM promotions` + promotionGridWhere(f, args) +
		" ORDER BY " + promotionGridOrder(f) + " LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.query(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("promotion_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []promotion.Promotion
	for rows.Next() {
		var p promotion.Promotion
		if err := rows.Scan(&p.ID, &p.Name, &p.Type, &p.Priority, &p.Active, &p.StartAt, &p.EndAt,
			&p.Conditions, &p.Actions, &p.CouponBound, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("promotion_repo: grid: scan: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("promotion_repo: grid: rows: %w", err)
	}
	return out, nil
}

// CountPromotionGrid counts the promotions the filter matches.
func (r *PromotionRepo) CountPromotionGrid(ctx context.Context, f promotion.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.queryRow(ctx, "SELECT COUNT(*) FROM promotions"+promotionGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("promotion_repo: grid count: %w", err)
	}
	return n, nil
}

// SetPromotionsActive locks the promotions in id order, refuses unknown
// ones, then sets active on all of them. One transaction (PR-1918e).
func (r *PromotionRepo) SetPromotionsActive(ctx context.Context, ids []string, active bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("promotion_repo: batch: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id::text FROM promotions WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return fmt.Errorf("promotion_repo: batch: lock: %w", err)
	}
	found := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("promotion_repo: batch: scan: %w", err)
		}
		found[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("promotion_repo: batch: rows: %w", err)
	}
	rows.Close()

	var refused []promotion.BatchRowError
	for _, id := range ids {
		if !found[id] {
			refused = append(refused, promotion.BatchRowError{PromotionID: id, Message: "promotion not found"})
		}
	}
	if len(refused) > 0 {
		return &promotion.BatchRefusedError{Rows: refused}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE promotions SET active = $2, updated_at = $3 WHERE id = ANY($1::uuid[]) AND active <> $2`,
		ids, active, time.Now().UTC()); err != nil {
		return fmt.Errorf("promotion_repo: batch: update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("promotion_repo: batch: commit: %w", err)
	}
	return nil
}
