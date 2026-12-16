-- PR-1913e: a product's own tax class. NULL = the class from the product
-- type and the store's default class (Settings → Tax), as before.
ALTER TABLE products
    ADD COLUMN tax_class TEXT,
    ADD CONSTRAINT products_tax_class_check CHECK (tax_class IS NULL OR tax_class IN ('standard', 'reduced', 'zero', 'digital'));
