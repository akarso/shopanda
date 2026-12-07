CREATE TABLE checkout_method_settings (
  kind              TEXT NOT NULL CHECK (kind IN ('shipping','payment')),
  code              TEXT NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,31}$'),
  store_id          TEXT NULL REFERENCES stores(id) ON DELETE CASCADE, -- NULL = global
  enabled           BOOLEAN NULL,
  title             TEXT NULL,
  sort_order        INT NULL,
  allowed_countries TEXT[] NULL,  -- NULL inherit; '{}' = every sell-to country
  min_order_total   BIGINT NULL,  -- minor units, order currency
  max_order_total   BIGINT NULL,
  fields            JSONB NOT NULL DEFAULT '{}',
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (kind, code, store_id)
);
