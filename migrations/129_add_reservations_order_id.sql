-- Phase 19 PR-1904: a checkout's reservations are linked to the order once it
-- is saved, so order.paid can confirm them, order.failed can release them, and
-- the expiry sweep can confirm (not release) an expired hold of a paid order.
-- NULL means the hold is still pre-order (15 min checkout hold).
-- ON DELETE SET NULL: deleting an order turns its holds back into unlinked
-- holds, which the sweep releases when they expire.

ALTER TABLE reservations
    ADD COLUMN order_id UUID REFERENCES orders(id) ON DELETE SET NULL;

CREATE INDEX idx_reservations_order_id ON reservations (order_id)
    WHERE order_id IS NOT NULL;
