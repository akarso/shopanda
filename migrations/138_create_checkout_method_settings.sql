CREATE SEQUENCE checkout_method_settings_revision_seq AS BIGINT;

CREATE TABLE checkout_method_settings (
  kind              TEXT NOT NULL CHECK (kind IN ('shipping','payment')),
  code              TEXT NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,31}$'),
  store_id          TEXT NULL REFERENCES stores(id) ON DELETE CASCADE, -- NULL = global
  enabled           BOOLEAN NULL,
  title             TEXT NULL,
  sort_order        INT NULL,
  allowed_countries TEXT[] NULL,  -- NULL inherit; '{}' = every sell-to country
  min_order_total   BIGINT NULL,  -- minor units, store currency
  max_order_total   BIGINT NULL,
  fields            JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(fields) = 'object'),
  revision          BIGINT NOT NULL DEFAULT nextval('checkout_method_settings_revision_seq'),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (store_id IS NOT NULL OR (min_order_total IS NULL AND max_order_total IS NULL)),
  CHECK (min_order_total >= 0 AND max_order_total >= 0 AND min_order_total <= max_order_total),
  UNIQUE NULLS NOT DISTINCT (kind, code, store_id)
);

ALTER SEQUENCE checkout_method_settings_revision_seq OWNED BY checkout_method_settings.revision;
