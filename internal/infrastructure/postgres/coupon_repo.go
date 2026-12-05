package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/promotion"
)

var (
	_ promotion.CouponRepository      = (*CouponRepo)(nil)
	_ promotion.CouponUsageRepository = (*CouponRepo)(nil)
)

// CouponRepo implements promotion.CouponRepository using PostgreSQL.
type CouponRepo struct {
	db *sql.DB
	tx *sql.Tx
}

// NewCouponRepo returns a new CouponRepo backed by db.
func NewCouponRepo(db *sql.DB) (*CouponRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewCouponRepo: nil *sql.DB")
	}
	return &CouponRepo{db: db}, nil
}

// WithTx returns a repo bound to the given transaction.
func (r *CouponRepo) WithTx(tx *sql.Tx) *CouponRepo {
	return &CouponRepo{db: r.db, tx: tx}
}

// UsageWithTx returns the usage counter bound to tx, so checkout counts a
// coupon use in the transaction that saves the order (PR-1912).
func (r *CouponRepo) UsageWithTx(tx *sql.Tx) promotion.CouponUsageRepository {
	return r.WithTx(tx)
}

func (r *CouponRepo) queryRow(ctx context.Context, q string, args ...interface{}) *sql.Row {
	if r.tx != nil {
		return r.tx.QueryRowContext(ctx, q, args...)
	}
	return r.db.QueryRowContext(ctx, q, args...)
}

func (r *CouponRepo) query(ctx context.Context, q string, args ...interface{}) (*sql.Rows, error) {
	if r.tx != nil {
		return r.tx.QueryContext(ctx, q, args...)
	}
	return r.db.QueryContext(ctx, q, args...)
}

func (r *CouponRepo) exec(ctx context.Context, q string, args ...interface{}) (sql.Result, error) {
	if r.tx != nil {
		return r.tx.ExecContext(ctx, q, args...)
	}
	return r.db.ExecContext(ctx, q, args...)
}

// FindByCode matches code case-insensitively, ignoring surrounding spaces.
// Stored codes are upper case (CHECK constraint), so the normalized code is
// compared with the unique index directly.
func (r *CouponRepo) FindByCode(ctx context.Context, code string) (*promotion.Coupon, error) {
	code = promotion.NormalizeCouponCode(code)
	if code == "" {
		return nil, nil
	}
	const q = `SELECT id, code, promotion_id, usage_limit, usage_count,
		active, created_at, updated_at
		FROM coupons WHERE code = $1`

	c := &promotion.Coupon{}
	err := r.queryRow(ctx, q, code).Scan(
		&c.ID, &c.Code, &c.PromotionID, &c.UsageLimit, &c.UsageCount,
		&c.Active, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: find by code: %w", err)
	}
	return c, nil
}

func (r *CouponRepo) FindByID(ctx context.Context, id string) (*promotion.Coupon, error) {
	const q = `SELECT id, code, promotion_id, usage_limit, usage_count,
		active, created_at, updated_at
		FROM coupons WHERE id = $1`

	c := &promotion.Coupon{}
	err := r.queryRow(ctx, q, id).Scan(
		&c.ID, &c.Code, &c.PromotionID, &c.UsageLimit, &c.UsageCount,
		&c.Active, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: find by id: %w", err)
	}
	return c, nil
}

func (r *CouponRepo) List(ctx context.Context, offset, limit int) ([]promotion.Coupon, error) {
	const q = `SELECT id, code, promotion_id, usage_limit, usage_count,
		active, created_at, updated_at
		FROM coupons
		ORDER BY created_at DESC, id DESC
		LIMIT $1 OFFSET $2`

	rows, err := r.query(ctx, q, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: list: %w", err)
	}
	defer rows.Close()

	var result []promotion.Coupon
	for rows.Next() {
		var c promotion.Coupon
		if err := rows.Scan(
			&c.ID, &c.Code, &c.PromotionID, &c.UsageLimit, &c.UsageCount,
			&c.Active, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("coupon_repo: list scan: %w", err)
		}
		result = append(result, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("coupon_repo: list rows: %w", err)
	}
	return result, nil
}

func (r *CouponRepo) ListByPromotion(ctx context.Context, promotionID string) ([]promotion.Coupon, error) {
	const q = `SELECT id, code, promotion_id, usage_limit, usage_count,
		active, created_at, updated_at
		FROM coupons WHERE promotion_id = $1
		ORDER BY created_at ASC`

	rows, err := r.query(ctx, q, promotionID)
	if err != nil {
		return nil, fmt.Errorf("coupon_repo: list by promotion: %w", err)
	}
	defer rows.Close()

	var result []promotion.Coupon
	for rows.Next() {
		var c promotion.Coupon
		if err := rows.Scan(
			&c.ID, &c.Code, &c.PromotionID, &c.UsageLimit, &c.UsageCount,
			&c.Active, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("coupon_repo: list scan: %w", err)
		}
		result = append(result, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("coupon_repo: list rows: %w", err)
	}
	return result, nil
}

// Save inserts a coupon or updates its settings. An update never writes
// usage_count: only ConsumeUse and ReleaseOrderUse change it, so an admin
// edit made from a stale read cannot undo uses counted meanwhile (PR-1912).
func (r *CouponRepo) Save(ctx context.Context, c *promotion.Coupon) error {
	if c == nil {
		return fmt.Errorf("coupon_repo: save: coupon must not be nil")
	}
	const q = `INSERT INTO coupons
		(id, code, promotion_id, usage_limit, usage_count, active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			code         = EXCLUDED.code,
			promotion_id = EXCLUDED.promotion_id,
			usage_limit  = EXCLUDED.usage_limit,
			active       = EXCLUDED.active,
			updated_at   = EXCLUDED.updated_at`

	_, err := r.exec(ctx, q,
		c.ID, c.Code, c.PromotionID, c.UsageLimit, c.UsageCount,
		c.Active, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("coupon_repo: save: %w", err)
	}
	return nil
}

func (r *CouponRepo) Delete(ctx context.Context, id string) error {
	const q = `DELETE FROM coupons WHERE id = $1`
	res, err := r.exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("coupon_repo: delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("coupon_repo: delete rows affected: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("coupon_repo: delete: coupon %s not found", id)
	}
	return nil
}

// ConsumeUse adds one use to the active coupon code when its limit allows
// (usage_limit 0 = unlimited). The conditional UPDATE locks the coupon row,
// so concurrent checkouts cannot pass the limit. Run it in the transaction
// that saves the order (UsageWithTx) so a failed save gives the use back.
func (r *CouponRepo) ConsumeUse(ctx context.Context, code string) (bool, error) {
	code = promotion.NormalizeCouponCode(code)
	if code == "" {
		return false, nil
	}
	const q = `UPDATE coupons
		SET usage_count = usage_count + 1, updated_at = now()
		WHERE code = $1 AND active
		  AND (usage_limit = 0 OR usage_count < usage_limit)
		RETURNING id`
	var couponID string
	err := r.queryRow(ctx, q, code).Scan(&couponID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("coupon_repo: consume use: %w", err)
	}
	return true, nil
}

// ReleaseOrderUse gives back the use a failed order consumed. One statement
// marks the order's use released (only once: coupon_released_at IS NULL) and
// decrements the coupon; a concurrent second release finds the order already
// marked and changes nothing. It returns true when a use was given back.
func (r *CouponRepo) ReleaseOrderUse(ctx context.Context, orderID string) (bool, error) {
	if orderID == "" {
		return false, nil
	}
	const q = `WITH released AS (
			UPDATE orders SET coupon_released_at = now()
			WHERE id = $1 AND status = 'failed'
			  AND coupon_code IS NOT NULL AND coupon_released_at IS NULL
			RETURNING coupon_code
		)
		UPDATE coupons c
		SET usage_count = c.usage_count - 1, updated_at = now()
		FROM released
		WHERE c.code = released.coupon_code AND c.usage_count > 0
		RETURNING c.id`
	var couponID string
	err := r.queryRow(ctx, q, orderID).Scan(&couponID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("coupon_repo: release use for order %s: %w", orderID, err)
	}
	return true, nil
}

// recountOrderUse counts again the coupon use a failed order gave back,
// for a late payment (PR-1920), in the transaction r is bound to
// (WithTx). The order row must already be locked by that transaction.
// Nothing happens when the order has no coupon or its use was never given
// back (order.failed not handled yet). When the coupon refuses the use
// (used up, inactive or deleted) exhausted is true and the order keeps
// coupon_released_at: the shopper already paid the discounted price, so
// the caller does not fail the revive.
func (r *CouponRepo) recountOrderUse(ctx context.Context, orderID string) (code string, counted, exhausted bool, err error) {
	var couponCode sql.NullString
	var released bool
	err = r.queryRow(ctx,
		`SELECT coupon_code, coupon_released_at IS NOT NULL FROM orders WHERE id = $1`,
		orderID,
	).Scan(&couponCode, &released)
	if err != nil {
		return "", false, false, fmt.Errorf("coupon_repo: recount use for order %s: %w", orderID, err)
	}
	if !couponCode.Valid || couponCode.String == "" {
		return "", false, false, nil
	}
	code = couponCode.String
	if !released {
		return code, false, false, nil
	}
	ok, err := r.ConsumeUse(ctx, code)
	if err != nil {
		return code, false, false, err
	}
	if !ok {
		return code, false, true, nil
	}
	if _, err := r.exec(ctx, `UPDATE orders SET coupon_released_at = NULL WHERE id = $1`, orderID); err != nil {
		return code, false, false, fmt.Errorf("coupon_repo: recount use for order %s: %w", orderID, err)
	}
	return code, true, false, nil
}
