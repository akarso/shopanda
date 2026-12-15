-- PR-2210: the Phase 21 promotion time zone becomes the regional shop time
-- zone. Copy it to locale.time_zone unless that is already set. The old key
-- stays (still read as a fallback until the end of Phase 22) so a rollback
-- keeps working.
INSERT INTO config (key, value)
SELECT 'locale.time_zone', value
FROM config
WHERE key = 'marketing.promotions.time_zone'
ON CONFLICT (key) DO NOTHING;
