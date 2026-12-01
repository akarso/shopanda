-- One page target per menu. URL and category rows may share a target
-- (two labels, one href), so the unique key is page links only.
-- Keep the earliest row when a previous seed inserted duplicates.

DELETE FROM menu_items AS extra
WHERE extra.link_type = 'page'
  AND extra.link_target <> ''
  AND extra.id <> (
    SELECT keep.id
    FROM menu_items AS keep
    WHERE keep.menu_id = extra.menu_id
      AND keep.link_type = 'page'
      AND keep.link_target = extra.link_target
    ORDER BY keep.position ASC, keep.created_at ASC, keep.id ASC
    LIMIT 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS menu_items_page_target_key
    ON menu_items (menu_id, link_target)
    WHERE link_type = 'page' AND link_target <> '';
