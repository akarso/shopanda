-- One page target per menu, compared case-insensitively. URL and category
-- rows may share a target. Children of a removed duplicate are moved onto the
-- surviving row first: parent_id is ON DELETE CASCADE, so deleting a parent
-- would drop its submenu. A removed label is written to the migrate log.

DO $$
DECLARE
    rec record;
BEGIN
    CREATE TEMP TABLE doomed_page_links ON COMMIT DROP AS
    SELECT extra.id,
           extra.parent_id,
           keep.id AS keeper_id
    FROM menu_items AS extra
    JOIN LATERAL (
        SELECT keep.id
        FROM menu_items AS keep
        WHERE keep.menu_id = extra.menu_id
          AND keep.link_type = 'page'
          AND keep.link_target <> ''
          AND lower(keep.link_target) = lower(extra.link_target)
        ORDER BY keep.position ASC, keep.created_at ASC, keep.id ASC
        LIMIT 1
    ) AS keep ON true
    WHERE extra.link_type = 'page'
      AND extra.link_target <> ''
      AND extra.id <> keep.id;

    UPDATE menu_items AS child
    SET parent_id = CASE
            WHEN child.id = doomed.keeper_id THEN doomed.parent_id
            WHEN EXISTS (
                WITH RECURSIVE walk AS (
                    SELECT id, parent_id, 0 AS depth
                    FROM menu_items
                    WHERE id = doomed.keeper_id
                    UNION ALL
                    SELECT parent.id, parent.parent_id, walk.depth + 1
                    FROM menu_items AS parent
                    JOIN walk ON parent.id = walk.parent_id
                    WHERE walk.parent_id IS NOT NULL
                      AND walk.depth < 50
                )
                SELECT 1 FROM walk WHERE id = child.id AND depth > 0
            ) THEN doomed.parent_id
            ELSE doomed.keeper_id
        END,
        updated_at = now()
    FROM doomed_page_links AS doomed
    WHERE child.parent_id = doomed.id;

    CREATE TEMP TABLE removed_page_links ON COMMIT DROP AS
    WITH deleted AS (
        DELETE FROM menu_items AS extra
        USING doomed_page_links AS doomed
        WHERE extra.id = doomed.id
        RETURNING extra.id::text AS id, extra.label
    )
    SELECT id, label FROM deleted;

    FOR rec IN SELECT id, label FROM removed_page_links LOOP
        RAISE NOTICE 'menu page-link duplicate removed: id=% label=%', rec.id, rec.label;
    END LOOP;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS menu_items_page_target_key
    ON menu_items (menu_id, lower(link_target))
    WHERE link_type = 'page' AND link_target <> '';
