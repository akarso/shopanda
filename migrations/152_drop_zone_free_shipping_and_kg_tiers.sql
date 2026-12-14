-- PR-2146: legacy shipping columns kept for rolling deploys.
-- The zone free-shipping threshold (migration 038) was never used at checkout;
-- the Free shipping method replaced it (PR-2010).
-- Rate tier kg bounds (migration 036) were copied to grams by migration 148;
-- reads use grams since PR-2011 and no released binary needs the kg columns.
ALTER TABLE shipping_zones
    DROP CONSTRAINT IF EXISTS chk_free_shipping_invariant,
    DROP COLUMN IF EXISTS free_shipping_threshold,
    DROP COLUMN IF EXISTS free_shipping_currency;

ALTER TABLE shipping_rate_tiers
    DROP COLUMN IF EXISTS min_weight,
    DROP COLUMN IF EXISTS max_weight;
