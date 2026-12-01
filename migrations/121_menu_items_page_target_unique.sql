-- One page target per menu, compared case-insensitively. URL and category
-- rows may share a target. Children of a removed duplicate are moved onto the
-- surviving row first: parent_id is ON DELETE CASCADE, so deleting a parent
-- would drop its submenu. A parent that is itself a duplicate is skipped, so
-- the survivor is not moved onto a row the same statement deletes. Removed
-- labels are emitted at WARNING (the server log level Postgres stores by default).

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

    CREATE TEMP TABLE doomed_safe_parent ON COMMIT DROP AS
    WITH RECURSIVE walk AS (
        SELECT d.id,
               d.keeper_id,
               d.parent_id AS candidate,
               ARRAY[d.id]::uuid[] AS seen
        FROM doomed_page_links d
        UNION ALL
        SELECT w.id,
               w.keeper_id,
               nxt.parent_id,
               w.seen || nxt.id
        FROM walk w
        JOIN doomed_page_links nxt ON nxt.id = w.candidate
        WHERE NOT nxt.id = ANY (w.seen)
    ),
    picked AS (
        SELECT DISTINCT ON (id) id, candidate
        FROM walk
        WHERE candidate IS NULL
           OR NOT EXISTS (
                SELECT 1 FROM doomed_page_links d WHERE d.id = walk.candidate
           )
        ORDER BY id, cardinality(seen) DESC
    )
    SELECT d.id, d.keeper_id, p.candidate AS safe_parent
    FROM doomed_page_links d
    LEFT JOIN picked p ON p.id = d.id;

    UPDATE menu_items AS child
    SET parent_id = CASE
            WHEN child.id = doomed.keeper_id THEN doomed.safe_parent
            WHEN EXISTS (
                WITH RECURSIVE walk AS (
                    SELECT id, parent_id, ARRAY[id]::uuid[] AS seen
                    FROM menu_items
                    WHERE id = doomed.keeper_id
                    UNION ALL
                    SELECT parent.id, parent.parent_id, walk.seen || parent.id
                    FROM menu_items AS parent
                    JOIN walk ON parent.id = walk.parent_id
                    WHERE walk.parent_id IS NOT NULL
                      AND NOT parent.id = ANY (walk.seen)
                )
                SELECT 1 FROM walk WHERE id = child.id AND id <> doomed.keeper_id
            ) THEN doomed.safe_parent
            ELSE doomed.keeper_id
        END,
        updated_at = now()
    FROM doomed_safe_parent AS doomed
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
        RAISE WARNING 'menu page-link duplicate removed: id=% label=%', rec.id, rec.label;
    END LOOP;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS menu_items_page_target_key
    ON menu_items (menu_id, lower(link_target))
    WHERE link_type = 'page' AND link_target <> '';
