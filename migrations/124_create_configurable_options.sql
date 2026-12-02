-- PR-1088 (Phase 12): shopper-facing choices on a configurable product.
-- The product type check lives in the application service. Deleting the
-- product removes its options. These rows do not create variants and do
-- not change price or stock.
-- Position bounds match catalog.MaxConfigurableOptions and
-- catalog.MaxConfigurableOptionValues.

CREATE TABLE IF NOT EXISTS configurable_options (
    id          UUID PRIMARY KEY,
    product_id  UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    code        TEXT NOT NULL,
    label       TEXT NOT NULL,
    position    INT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (product_id, code),
    UNIQUE (product_id, position),
    CHECK (position >= 0 AND position < 5),
    CHECK (code ~ '^[a-z][a-z0-9_]{0,63}$'),
    CHECK (char_length(btrim(label)) BETWEEN 1 AND 120)
);

CREATE INDEX IF NOT EXISTS idx_configurable_options_product
    ON configurable_options (product_id, position);

CREATE TABLE IF NOT EXISTS configurable_option_values (
    id          UUID PRIMARY KEY,
    option_id   UUID NOT NULL REFERENCES configurable_options(id) ON DELETE CASCADE,
    code        TEXT NOT NULL,
    label       TEXT NOT NULL,
    position    INT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (option_id, code),
    UNIQUE (option_id, position),
    CHECK (position >= 0 AND position < 50),
    CHECK (code ~ '^[a-z][a-z0-9_]{0,63}$'),
    CHECK (char_length(btrim(label)) BETWEEN 1 AND 120)
);

CREATE INDEX IF NOT EXISTS idx_configurable_option_values_option
    ON configurable_option_values (option_id, position);
