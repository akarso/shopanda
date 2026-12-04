-- Phase 19 PR-1926 (decision D9): a return refunds the VAT paid on the
-- returned lines, and the shipping (with its VAT) when the whole order comes
-- back.
-- order_items.tax_amount is the line VAT from checkout pricing (the sum of
-- the line's tax adjustments; exploded bundle lines share the parent VAT by
-- net value). Legacy rows default to 0: the order stored no line VAT before;
-- a refund then spreads the order's goods VAT over the lines (rows are not
-- rewritten).

ALTER TABLE order_items
    ADD COLUMN tax_amount BIGINT NOT NULL DEFAULT 0
        CHECK (tax_amount >= 0);

-- refund_tax_amount is the VAT a return line refunds, fixed when the return
-- is requested like refund_amount (131). Existing rows refunded no VAT.
ALTER TABLE order_return_items
    ADD COLUMN refund_tax_amount BIGINT NOT NULL DEFAULT 0
        CHECK (refund_tax_amount >= 0);

-- The shipping and shipping VAT refunded with a return: set on the return
-- that makes every order line fully returned, 0 on every other return.
ALTER TABLE order_returns
    ADD COLUMN shipping_refund_amount BIGINT NOT NULL DEFAULT 0
        CHECK (shipping_refund_amount >= 0),
    ADD COLUMN shipping_tax_refund_amount BIGINT NOT NULL DEFAULT 0
        CHECK (shipping_tax_refund_amount >= 0);
