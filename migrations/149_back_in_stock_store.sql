-- PR-2125: a back-in-stock sign-up remembers its store and the shopper's
-- language, so its emails use that store's branding and templates in that
-- language. NULL (rows from before, or a deleted store) means the default
-- store and its language.
ALTER TABLE back_in_stock_subscriptions
    ADD COLUMN IF NOT EXISTS store_id TEXT NULL REFERENCES stores(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS language TEXT NULL;
