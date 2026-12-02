-- Phase 12 PR-1089: a non-zero standard rate creates a missing digital row.
-- An existing digital row is left alone, including a different rate and rate 0.
-- Updating or deleting standard does not change digital. Setting standard to 0
-- leaves the previous digital rate in place.
-- A zero-bps standard row does not create digital. A later update of that row
-- to a positive rate does, when digital is still missing.
-- Changing a standard row's country or store_id creates a digital row for the
-- new key and leaves the old digital row.
-- The INSERT below covers standard rows added after migration 108.

INSERT INTO tax_rates (id, country, class, store_id, rate)
SELECT gen_random_uuid(), country, 'digital', store_id, rate
FROM tax_rates
WHERE class = 'standard'
  AND rate > 0
ON CONFLICT (country, class, store_id) DO NOTHING;

CREATE OR REPLACE FUNCTION tax_rates_mirror_standard_to_digital() RETURNS trigger AS $$
BEGIN
    INSERT INTO tax_rates (id, country, class, store_id, rate)
    VALUES (gen_random_uuid(), NEW.country, 'digital', NEW.store_id, NEW.rate)
    ON CONFLICT (country, class, store_id) DO NOTHING;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS tax_rates_mirror_digital ON tax_rates;
CREATE TRIGGER tax_rates_mirror_digital
    AFTER INSERT OR UPDATE OF country, class, store_id, rate ON tax_rates
    FOR EACH ROW
    WHEN (NEW.class = 'standard' AND NEW.rate > 0)
    EXECUTE FUNCTION tax_rates_mirror_standard_to_digital();
