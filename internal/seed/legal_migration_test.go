package seed

import (
	"context"
	"os"
	"testing"

	"github.com/akarso/shopanda/pkg/pluginsdk/harness"
)

func TestMigration121_ReparentsChildrenOfDuplicatePageLinks(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	if _, err := iso.DB.ExecContext(ctx, `DROP INDEX IF EXISTS menu_items_page_target_key`); err != nil {
		t.Fatalf("drop index: %v", err)
	}

	const (
		pageX        = "00000000-0000-4000-8000-000000000701"
		pageQ        = "00000000-0000-4000-8000-000000000711"
		doomedParent = "00000000-0000-4000-8000-000000000702"
		keeper       = "00000000-0000-4000-8000-000000000703"
		child        = "00000000-0000-4000-8000-000000000704"
		grandchild   = "00000000-0000-4000-8000-000000000705"
		doomedNested = "00000000-0000-4000-8000-000000000712"
		keeperNested = "00000000-0000-4000-8000-000000000713"
	)
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, is_active)
		VALUES
			($1, 'dup-x', 'X', '', true),
			($2, 'dup-q', 'Q', '', true)
	`, pageX, pageQ); err != nil {
		t.Fatalf("pages: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active, created_at)
		VALUES
			($1, $7, NULL, 'Keeper', 'page', $8, 0, true, now()),
			($2, $7, NULL, 'Parent duplicate', 'page', $8, 2, true, now()),
			($3, $7, $2, 'Child', 'url', 'https://example.com/child', 0, true, now()),
			($4, $7, $3, 'Grandchild', 'url', 'https://example.com/grand', 0, true, now()),
			($5, $7, NULL, 'Nested doomed', 'page', $9, 5, true, now()),
			($6, $7, $5, 'Nested keeper', 'page', $9, 1, true, now())
	`, keeper, doomedParent, child, grandchild, doomedNested, keeperNested, footerMenuID, pageX, pageQ); err != nil {
		t.Fatalf("items: %v", err)
	}

	body, err := os.ReadFile("../../migrations/121_menu_items_page_target_unique.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, string(body)); err != nil {
		t.Fatalf("migration: %v", err)
	}

	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, doomedParent); got != 0 {
		t.Fatalf("doomed parent remained")
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, doomedNested); got != 0 {
		t.Fatalf("nested doomed row remained")
	}
	childRow := loadMenuItem(t, ctx, iso.DB, child)
	if childRow.parentID != keeper || childRow.label != "Child" {
		t.Fatalf("child = %+v, want parent %s", childRow, keeper)
	}
	grandRow := loadMenuItem(t, ctx, iso.DB, grandchild)
	if grandRow.parentID != child || grandRow.label != "Grandchild" {
		t.Fatalf("grandchild = %+v", grandRow)
	}
	keeperRow := loadMenuItem(t, ctx, iso.DB, keeper)
	if keeperRow.label != "Keeper" || keeperRow.parentID != "" {
		t.Fatalf("keeper = %+v", keeperRow)
	}
	nested := loadMenuItem(t, ctx, iso.DB, keeperNested)
	if nested.label != "Nested keeper" || nested.parentID != "" {
		t.Fatalf("nested keeper = %+v", nested)
	}
}
