-- Checkout and saved addresses offer only countries on active shipping zones.
-- Shops that never created a zone keep the previous storefront list.
INSERT INTO shipping_zones (
    id,
    name,
    countries,
    priority,
    active,
    free_shipping_threshold,
    free_shipping_currency,
    created_at,
    updated_at
)
SELECT
    '00000000-0000-4000-8000-0000000005e1',
    'Default',
    ARRAY['DE', 'FR', 'IT', 'NL', 'ES', 'US'],
    0,
    true,
    0,
    'EUR',
    now(),
    now()
WHERE NOT EXISTS (SELECT 1 FROM shipping_zones);
