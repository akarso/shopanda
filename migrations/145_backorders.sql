-- PR-1982: backorders.
-- stock.quantity may go below zero when backorders are allowed: a negative
-- value is the number of units owed to customers (D4: it stays the sellable
-- quantity, so holds subtract from it as before).
ALTER TABLE stock DROP CONSTRAINT IF EXISTS stock_quantity_check;

-- A product's own stock rules. No row = follow the shop setting.
-- backorders NULL = use shop setting; backorder_limit NULL = no limit.
CREATE TABLE IF NOT EXISTS product_stock_settings (
    product_id      UUID PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
    backorders      TEXT NULL CHECK (backorders IN ('allow', 'refuse')),
    backorder_limit INT NULL CHECK (backorder_limit >= 0),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Units of an order line that were sold below zero stock (0 = none).
ALTER TABLE order_items ADD COLUMN IF NOT EXISTS backordered_qty INT NOT NULL DEFAULT 0;
