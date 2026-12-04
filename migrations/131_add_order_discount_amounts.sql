-- Phase 19 PR-1917 (decision D6): discounts are stored per order line.
-- order_items.unit_price stays the gross shelf price; discount_amount is the
-- line's catalog discounts plus its share of cart discounts. The line net is
-- unit_price * quantity - discount_amount, and orders.total_amount is now the
-- sum of line nets (goods net total). orders.discount_amount is the sum of the
-- line discounts, kept for display and reporting.
-- Legacy rows default to 0 (discounts never reached the order before).

ALTER TABLE order_items
    ADD COLUMN discount_amount BIGINT NOT NULL DEFAULT 0
        CHECK (discount_amount >= 0);

ALTER TABLE orders
    ADD COLUMN discount_amount BIGINT NOT NULL DEFAULT 0
        CHECK (discount_amount >= 0);

-- Invoice and credit-note lines show the unit price, the line discount and
-- the net; the document subtotal is the sum of line nets.
ALTER TABLE invoice_items
    ADD COLUMN discount_amount BIGINT NOT NULL DEFAULT 0
        CHECK (discount_amount >= 0);

ALTER TABLE credit_note_items
    ADD COLUMN discount_amount BIGINT NOT NULL DEFAULT 0
        CHECK (discount_amount >= 0);

-- A return line refunds its share of the order line net, fixed when the
-- return is requested. Existing rows refunded unit_price * quantity.
ALTER TABLE order_return_items
    ADD COLUMN refund_amount BIGINT;

UPDATE order_return_items SET refund_amount = unit_price * quantity;

ALTER TABLE order_return_items
    ALTER COLUMN refund_amount SET NOT NULL,
    ADD CONSTRAINT order_return_items_refund_amount_check CHECK (refund_amount >= 0);
