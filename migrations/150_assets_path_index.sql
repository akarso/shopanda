-- PR-2131: product CSV import matches image URLs to media assets by path.
CREATE INDEX IF NOT EXISTS assets_path_idx ON assets (path);
