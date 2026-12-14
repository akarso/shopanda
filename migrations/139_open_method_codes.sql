-- Keep the constraints aligned with checkoutmethod.ValidCode.
ALTER TABLE payments
    DROP CONSTRAINT payments_method_check,
    ADD CONSTRAINT payments_method_check
        CHECK (method ~ '^[a-z][a-z0-9_]{1,31}$');

ALTER TABLE shipments
    DROP CONSTRAINT shipments_method_check,
    ADD CONSTRAINT shipments_method_check
        CHECK (method ~ '^[a-z][a-z0-9_]{1,31}$');
