-- Phase 19 PR-1928 (F37): the database must accept every method the domain
-- accepts. Migration 012 allowed only 'manual' payments, so a Stripe payment
-- row was refused and card checkout could not complete on Postgres.
-- Migration 013 allowed only 'flat_rate' shipments, refusing the
-- weight_based and free_shipping methods the domain supports.
-- Unknown methods are still refused.

ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_method_check;
ALTER TABLE payments ADD CONSTRAINT payments_method_check
    CHECK (method IN ('manual', 'stripe'));

ALTER TABLE shipments DROP CONSTRAINT IF EXISTS shipments_method_check;
ALTER TABLE shipments ADD CONSTRAINT shipments_method_check
    CHECK (method IN ('flat_rate', 'weight_based', 'free_shipping'));
