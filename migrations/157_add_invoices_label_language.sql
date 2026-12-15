-- PR-2237b: seal the language of the invoice PDF labels at issue (the order
-- language, else the store's), next to format_locale and time_zone, so a
-- re-rendered PDF keeps its wording. '' = rows issued before this column:
-- the labels use the language of format_locale, else English.
ALTER TABLE invoices
    ADD COLUMN label_language TEXT NOT NULL DEFAULT '';
