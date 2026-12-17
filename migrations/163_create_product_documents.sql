-- Phase 19 PR-1962c2: public PDF documents (manuals, datasheets) listed on
-- a product page, in order. Deleting a product drops its list; a media file
-- a product lists cannot be deleted (RESTRICT; media delete names the
-- products first). titles holds a title per language tag.

CREATE TABLE IF NOT EXISTS product_documents (
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    asset_id   TEXT NOT NULL REFERENCES assets(id) ON DELETE RESTRICT,
    position   INTEGER NOT NULL,
    title      TEXT NOT NULL DEFAULT '',
    titles     JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (product_id, asset_id)
);

CREATE INDEX IF NOT EXISTS idx_product_documents_asset
    ON product_documents (asset_id);
