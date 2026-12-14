-- PR-1983: how a product with no stock is shown. NULL = use the shop
-- setting (config inventory.zero_stock_display, default out_of_stock).
ALTER TABLE product_stock_settings
    ADD COLUMN IF NOT EXISTS zero_stock_display TEXT NULL
    CHECK (zero_stock_display IN ('hide', 'out_of_stock', 'show_zero'));
