-- PR-2211: seal the time zone the invoice date is shown in (the shop
-- locale.time_zone at issue, Q4), next to format_locale (migration 153), so
-- a re-rendered PDF keeps its date. '' = rows issued before this column:
-- the date is taken in UTC, as before.
ALTER TABLE invoices
    ADD COLUMN time_zone TEXT NOT NULL DEFAULT '';
