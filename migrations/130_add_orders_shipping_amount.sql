-- Phase 19 PR-1913 (decision D7): the order charges shipping. shipping_amount
-- is the net shipping charge; shipping_tax_amount is its VAT at the order's
-- main rate and is already part of tax_amount (OSS reports one tax total).
-- Legacy rows default to 0 (shipping was not charged before).

ALTER TABLE orders
    ADD COLUMN shipping_amount BIGINT NOT NULL DEFAULT 0
        CHECK (shipping_amount >= 0),
    ADD COLUMN shipping_tax_amount BIGINT NOT NULL DEFAULT 0
        CHECK (shipping_tax_amount >= 0);

-- Store credit may cover shipping, not only the goods total. 052 capped it at
-- total_amount with an unnamed two-column CHECK (Postgres named it
-- orders_check); drop it by definition so a differently named copy goes too.
DO $$
DECLARE
    rec record;
BEGIN
    FOR rec IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'orders'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%store_credit_amount <= total_amount)%'
    LOOP
        EXECUTE format('ALTER TABLE orders DROP CONSTRAINT %I', rec.conname);
    END LOOP;
END $$;

ALTER TABLE orders ADD CONSTRAINT orders_store_credit_amount_check
    CHECK (store_credit_amount >= 0 AND store_credit_amount <= total_amount + shipping_amount);
