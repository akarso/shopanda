-- Phase 19 PR-1980: ordered upsell and cross-sell links between products.
-- A row says: product_id recommends related_id as kind, at position.
-- Both sides cascade on delete: deleting a product silently unlinks it.
-- Display only: a link never changes visibility or purchasability.

CREATE TABLE IF NOT EXISTS product_relations (
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('upsell', 'cross_sell')),
    related_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    PRIMARY KEY (product_id, kind, related_id),
    CHECK (product_id <> related_id)
);

CREATE INDEX IF NOT EXISTS idx_product_relations_related
    ON product_relations (related_id);
