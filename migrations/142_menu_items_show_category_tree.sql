-- Phase 19 PR-1977: a category menu item can list its child categories on
-- the storefront ("show category tree"). Off for every existing item.

ALTER TABLE menu_items
    ADD COLUMN IF NOT EXISTS show_category_tree BOOLEAN NOT NULL DEFAULT false;
