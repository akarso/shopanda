-- PR-1913g: "Prices include tax" (tax.included) is now read, and with
-- nothing stored it is on. Every store that exists now was charged VAT on
-- top, so pin it to false, keeping prices as they are. A store that already
-- has its own stored value keeps it: the merchant set it for that store. Stores created later have no row and price tax-inclusive (unless
-- the shop-wide tax.included says otherwise). The merchant turns it on per
-- store on Settings → Tax.
INSERT INTO config (key, value)
SELECT 'store::' || s.id || '::tax.included', 'false'::jsonb
FROM stores s
ON CONFLICT (key) DO NOTHING;
