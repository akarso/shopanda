-- PR-1094 (Phase 12): a binding's product must be the variant's product.
-- variants.id is already unique. The pair (id, product_id) is the key
-- the binding foreign key can reference. The service check stays so an
-- admin write still returns a validation error. This constraint is the
-- backstop when a write skips that check.

ALTER TABLE variants
    ADD CONSTRAINT variants_id_product_id_key UNIQUE (id, product_id);

ALTER TABLE configurable_variant_bindings
    ADD CONSTRAINT configurable_variant_bindings_variant_product_fkey
    FOREIGN KEY (variant_id, product_id)
    REFERENCES variants (id, product_id)
    ON DELETE CASCADE;
