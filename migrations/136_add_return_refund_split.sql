-- Phase 19 PR-1929 (F38, decision D10): a return refund is split between the
-- card and store credit like the order payment. card_refund_amount is what
-- the return sent to the payment provider (or settled offline for manual
-- payments); store_credit_refund_amount is the store credit given back to
-- the customer. Set when the return is refunded; they sum to the refund
-- total (lines net + VAT + shipping + shipping VAT). 0 on returns not yet
-- refunded.

ALTER TABLE order_returns
    ADD COLUMN card_refund_amount BIGINT NOT NULL DEFAULT 0
        CHECK (card_refund_amount >= 0),
    ADD COLUMN store_credit_refund_amount BIGINT NOT NULL DEFAULT 0
        CHECK (store_credit_refund_amount >= 0);

-- Returns refunded before this migration sent the whole refund to the card.
UPDATE order_returns r
SET card_refund_amount = r.shipping_refund_amount + r.shipping_tax_refund_amount
    + COALESCE((
        SELECT SUM(i.refund_amount + i.refund_tax_amount)
        FROM order_return_items i
        WHERE i.return_id = r.id
    ), 0)
WHERE r.status = 'refunded';
