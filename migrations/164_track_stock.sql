-- Phase 19 PR-1982b: "Track stock" per product. Shop default is config
-- inventory.track_stock ("on" / "off", missing = on); NULL follows it.
-- An untracked product always sells: nothing is reserved or taken from
-- its stock rows, which keep their quantity for when tracking is back on.
ALTER TABLE product_stock_settings
    ADD COLUMN IF NOT EXISTS track_stock TEXT NULL
    CHECK (track_stock IN ('on', 'off'));
