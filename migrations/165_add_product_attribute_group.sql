-- PR-2157: the attribute group chosen for a product (a group code from
-- config catalog.attribute_groups with PerProduct set). NULL = none chosen:
-- the admin product form shows every group, as before. Values of
-- attributes outside the group stay in products.attributes.
ALTER TABLE products
    ADD COLUMN IF NOT EXISTS attribute_group TEXT NULL;
