-- Phase 19 PR-1912: checkout counts one coupon use in the same transaction
-- that saves the order. coupon_code is the coupon whose use the order
-- consumed (NULL: no coupon, or an order from before usage counting).
-- coupon_released_at is set when order.failed gives that use back; it is set
-- once, so a repeated order.failed releases the use only once.
-- No FK to coupons: the order keeps the code it was sold with even if the
-- coupon is later deleted.

ALTER TABLE orders
    ADD COLUMN coupon_code TEXT,
    ADD COLUMN coupon_released_at TIMESTAMPTZ,
    ADD CONSTRAINT orders_coupon_released_requires_code
        CHECK (coupon_released_at IS NULL OR coupon_code IS NOT NULL);
