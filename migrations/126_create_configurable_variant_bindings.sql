-- PR-1094 (Phase 12): bind a configurable product's own variant to one
-- full set of option codes. Codes are the identity. Option row UUIDs are
-- not foreign keys. Deleting the product or the variant removes the binding.

CREATE TABLE IF NOT EXISTS configurable_variant_bindings (
    variant_id      UUID PRIMARY KEY REFERENCES variants(id) ON DELETE CASCADE,
    product_id      UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    combination_key TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (product_id, combination_key),
    CHECK (char_length(combination_key) BETWEEN 1 AND 2000)
);

CREATE INDEX IF NOT EXISTS idx_configurable_variant_bindings_product
    ON configurable_variant_bindings (product_id);

CREATE TABLE IF NOT EXISTS configurable_variant_binding_values (
    variant_id  UUID NOT NULL REFERENCES configurable_variant_bindings(variant_id) ON DELETE CASCADE,
    option_code TEXT NOT NULL,
    value_code  TEXT NOT NULL,
    PRIMARY KEY (variant_id, option_code),
    CHECK (option_code ~ '^[a-z][a-z0-9_]{0,63}$'),
    CHECK (value_code ~ '^[a-z][a-z0-9_]{0,63}$')
);
