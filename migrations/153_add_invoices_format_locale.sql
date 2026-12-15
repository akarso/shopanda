-- PR-2202: seal the invoice money format at issue time (order language +
-- default store country, e.g. 'pl-PL'), like the seller snapshot (migration
-- 118), so a re-rendered PDF matches the stored one. '' = rows issued before
-- this column: English format.
ALTER TABLE invoices
    ADD COLUMN format_locale TEXT NOT NULL DEFAULT '';
