-- PR-1992: "this item has weight" + weight in whole grams on products, and a
-- per-variant weight override in grams.
-- Existing physical products get has_weight = true with no weight (the admin
-- flags them); virtual and downloadable products get has_weight = false.
-- Old variants.weight (NUMERIC kg, 0 = unset) is copied to weight_grams and
-- no longer read or written by the app. It is kept so a binary from before
-- this migration still runs during a rolling deploy; drop it in a later
-- migration.
ALTER TABLE products
    ADD COLUMN has_weight BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN weight_grams INTEGER,
    ADD CONSTRAINT products_weight_grams_check CHECK (weight_grams IS NULL OR weight_grams BETWEEN 0 AND 1000000000);

UPDATE products SET has_weight = false WHERE type IN ('virtual', 'downloadable');

ALTER TABLE variants
    ADD COLUMN weight_grams INTEGER,
    ADD CONSTRAINT variants_weight_grams_check CHECK (weight_grams IS NULL OR weight_grams BETWEEN 0 AND 1000000000);

UPDATE variants SET weight_grams = LEAST(ROUND(weight * 1000), 1000000000)::INTEGER WHERE weight > 0;
