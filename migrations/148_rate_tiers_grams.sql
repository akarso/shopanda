-- PR-2011: shipping rate tiers in whole grams, like product weight (PR-1992).
-- The kg columns stay for rolling deploys and are still written; reads use grams.
ALTER TABLE shipping_rate_tiers
    ADD COLUMN IF NOT EXISTS min_grams BIGINT NOT NULL DEFAULT 0 CHECK (min_grams >= 0),
    ADD COLUMN IF NOT EXISTS max_grams BIGINT NOT NULL DEFAULT 0 CHECK (max_grams >= 0);

UPDATE shipping_rate_tiers
SET min_grams = ROUND(min_weight * 1000),
    max_grams = ROUND(max_weight * 1000);

ALTER TABLE shipping_rate_tiers
    ADD CONSTRAINT shipping_rate_tiers_grams_range CHECK (max_grams = 0 OR max_grams >= min_grams);
