-- Phase 19 PR-1927 (F36): the order charges the fee adjustments plugin
-- pricing steps add (pricing FeesTotal: cart-level and line-level fees).
-- fee_amount is net: core tax does not tax fees; a tax a plugin adds for its
-- fee is a tax adjustment and already part of tax_amount.
-- Legacy rows default to 0 (fees were not charged before).

ALTER TABLE orders
    ADD COLUMN fee_amount BIGINT NOT NULL DEFAULT 0
        CHECK (fee_amount >= 0);

-- Store credit may cover fees too (130 capped it at goods + shipping).
ALTER TABLE orders DROP CONSTRAINT orders_store_credit_amount_check;

ALTER TABLE orders ADD CONSTRAINT orders_store_credit_amount_check
    CHECK (store_credit_amount >= 0 AND store_credit_amount <= total_amount + shipping_amount + fee_amount);
