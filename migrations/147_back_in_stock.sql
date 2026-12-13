-- PR-1984: back-in-stock reminders. Shop switch is config
-- inventory.back_in_stock (default off); a product can turn it off.
ALTER TABLE product_stock_settings
    ADD COLUMN IF NOT EXISTS back_in_stock TEXT NULL
    CHECK (back_in_stock IN ('off'));

CREATE TABLE IF NOT EXISTS back_in_stock_subscriptions (
    id UUID PRIMARY KEY,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    email TEXT NOT NULL,
    customer_id UUID NULL REFERENCES customers(id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('pending', 'confirmed', 'notified', 'unsubscribed')),
    consent_text TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at TIMESTAMPTZ NULL,
    notified_at TIMESTAMPTZ NULL,
    unsubscribed_at TIMESTAMPTZ NULL
);

-- One open subscription per product and address.
CREATE UNIQUE INDEX IF NOT EXISTS back_in_stock_subscriptions_open_uq
    ON back_in_stock_subscriptions (product_id, email)
    WHERE status IN ('pending', 'confirmed');
CREATE INDEX IF NOT EXISTS back_in_stock_subscriptions_waiting_idx
    ON back_in_stock_subscriptions (product_id)
    WHERE status = 'confirmed';
CREATE INDEX IF NOT EXISTS back_in_stock_subscriptions_email_idx
    ON back_in_stock_subscriptions (email, created_at);
