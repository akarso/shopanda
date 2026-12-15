-- PR-2145: variants.weight (NUMERIC kg) was copied to weight_grams by
-- migration 144 and kept only for rolling deploys. No released binary reads
-- or writes it any more.
ALTER TABLE variants DROP COLUMN IF EXISTS weight;
