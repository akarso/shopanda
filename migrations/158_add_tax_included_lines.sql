-- PR-1913b: tax-inclusive pricing. An order line whose shelf price already
-- contains its VAT is marked tax_included; its net is unit_price × quantity
-- − discount_amount − tax_amount. An invoice line carries that VAT as
-- included_tax_amount so its net matches the order. Every existing row was
-- priced exclusive (VAT on top): false / 0.
ALTER TABLE order_items
    ADD COLUMN tax_included BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE invoice_items
    ADD COLUMN included_tax_amount BIGINT NOT NULL DEFAULT 0;
