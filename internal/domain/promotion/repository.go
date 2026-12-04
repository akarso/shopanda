package promotion

import "context"

// PromotionRepository defines persistence operations for promotions.
type PromotionRepository interface {
	// FindByID returns a promotion by ID. Returns (nil, nil) when not found.
	FindByID(ctx context.Context, id string) (*Promotion, error)

	// ListActive returns all active promotions of the given type, ordered by
	// priority (ascending). Promotions outside their start/end window are
	// excluded by the caller, not the query.
	ListActive(ctx context.Context, typ PromotionType) ([]Promotion, error)

	// List returns promotions ordered by created_at descending.
	List(ctx context.Context, offset, limit int) ([]Promotion, error)

	// Save creates or updates a promotion.
	Save(ctx context.Context, p *Promotion) error

	// Delete removes a promotion by ID.
	Delete(ctx context.Context, id string) error
}

// CouponRepository defines persistence operations for coupons.
type CouponRepository interface {
	// FindByCode returns a coupon by its unique code. Returns (nil, nil) when
	// not found.
	FindByCode(ctx context.Context, code string) (*Coupon, error)

	// FindByID returns a coupon by ID. Returns (nil, nil) when not found.
	FindByID(ctx context.Context, id string) (*Coupon, error)

	// ListByPromotion returns all coupons for a promotion.
	ListByPromotion(ctx context.Context, promotionID string) ([]Coupon, error)

	// List returns coupons ordered by created_at descending.
	List(ctx context.Context, offset, limit int) ([]Coupon, error)

	// Save creates or updates a coupon.
	Save(ctx context.Context, c *Coupon) error

	// Delete removes a coupon by ID.
	Delete(ctx context.Context, id string) error
}

// CouponUsageRepository counts coupon uses atomically (PR-1912).
type CouponUsageRepository interface {
	// ConsumeUse adds one use to the active coupon with this code when its
	// usage limit allows it (UsageLimit 0 = unlimited). It returns false when
	// the coupon is unknown, inactive or used up; nothing is changed then.
	ConsumeUse(ctx context.Context, code string) (bool, error)

	// ReleaseOrderUse gives back the use a failed order consumed. It is
	// idempotent: it returns false when the order consumed no use, is not
	// failed, or its use was already released.
	ReleaseOrderUse(ctx context.Context, orderID string) (bool, error)
}
