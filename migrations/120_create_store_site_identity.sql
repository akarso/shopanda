-- Store site identity / branding (PR-1222). Distinct from legal store_identities.
-- Length checks mirror internal/domain/store MaxSite* constants.
-- logo_cleared / favicon_cleared distinguish "never set (inherit legacy)" from explicit Clear.

CREATE TABLE store_site_identities (
    store_id          TEXT PRIMARY KEY REFERENCES stores(id) ON DELETE CASCADE,
    title             TEXT NOT NULL DEFAULT '' CHECK (char_length(title) <= 255),
    tagline           TEXT NOT NULL DEFAULT '' CHECK (char_length(tagline) <= 255),
    logo_media_id     TEXT REFERENCES assets(id) ON DELETE SET NULL,
    favicon_media_id  TEXT REFERENCES assets(id) ON DELETE SET NULL,
    logo_cleared      BOOLEAN NOT NULL DEFAULT false,
    favicon_cleared   BOOLEAN NOT NULL DEFAULT false,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
