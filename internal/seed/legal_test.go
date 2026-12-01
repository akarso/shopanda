package seed

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/pkg/pluginsdk/harness"
)

func TestLegalPagesSeeder_Name(t *testing.T) {
	if got := (&LegalPagesSeeder{}).Name(); got != "legal-pages" {
		t.Fatalf("Name() = %q", got)
	}
}

func TestLegalPageSpecs(t *testing.T) {
	specs := legalPageSpecs()
	want := []legalPageSpec{
		{slug: "about", title: "About", menuItemID: "00000000-0000-4000-8000-000000000521"},
		{slug: "privacy", title: "Privacy", menuItemID: "00000000-0000-4000-8000-000000000522"},
		{slug: "terms", title: "Terms", menuItemID: "00000000-0000-4000-8000-000000000523"},
		{slug: "imprint", title: "Imprint", menuItemID: "00000000-0000-4000-8000-000000000524"},
	}
	if len(specs) != len(want) {
		t.Fatalf("len = %d, want %d", len(specs), len(want))
	}
	seen := map[string]bool{}
	for i := range want {
		if specs[i] != want[i] {
			t.Errorf("spec[%d] = %+v, want %+v", i, specs[i], want[i])
		}
		if seen[specs[i].menuItemID] {
			t.Errorf("duplicate menu item id %s", specs[i].menuItemID)
		}
		seen[specs[i].menuItemID] = true
		if specs[i].menuItemID == footerMenuID {
			t.Errorf("menu item id collides with footer menu id")
		}
		if !id.IsValid(specs[i].menuItemID) {
			t.Errorf("menu item id %s is not a UUID v4", specs[i].menuItemID)
		}
	}
	if legalPagePlaceholder != "<p>Replace this with your legal text.</p>" {
		t.Fatalf("placeholder = %q", legalPagePlaceholder)
	}
}

func TestLegalPagesSeeder_Postgres(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	seeder := &LegalPagesSeeder{}

	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed without a default store: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM pages`); got != 0 {
		t.Fatalf("pages inserted without a default store: %d", got)
	}

	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}

	if _, err := iso.DB.ExecContext(ctx, `UPDATE menus SET code = 'footer-hidden' WHERE code = 'footer'`); err != nil {
		t.Fatalf("hide footer: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed with reserved footer id taken: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM pages`); got != 0 {
		t.Fatalf("pages inserted without a footer menu: %d", got)
	}
	if _, err := iso.DB.ExecContext(ctx, `UPDATE menus SET code = 'footer' WHERE code = 'footer-hidden'`); err != nil {
		t.Fatalf("restore footer: %v", err)
	}

	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM menus WHERE code = 'footer'`); err != nil {
		t.Fatalf("delete footer: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed recreating footer: %v", err)
	}
	var gotFooterID string
	if err := iso.DB.QueryRowContext(ctx, `SELECT id::text FROM menus WHERE code = 'footer'`).Scan(&gotFooterID); err != nil {
		t.Fatalf("footer id: %v", err)
	}
	if gotFooterID != footerMenuID {
		t.Fatalf("footer id = %s, want %s", gotFooterID, footerMenuID)
	}
	assertFreshLegalPages(t, ctx, iso.DB)

	if _, err := iso.DB.ExecContext(ctx, `
		UPDATE pages SET title = 'Merchant About', content = '<p>Ours.</p>', language = 'en' WHERE slug = 'about'
	`); err != nil {
		t.Fatalf("edit page: %v", err)
	}
	aboutID := legalSpec(t, "about").menuItemID
	if _, err := iso.DB.ExecContext(ctx, `UPDATE menu_items SET label = 'Our story' WHERE id = $1`, aboutID); err != nil {
		t.Fatalf("edit menu: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	assertPage(t, ctx, iso.DB, "about", "Merchant About", "<p>Ours.</p>", "en", false)
	about := loadMenuItem(t, ctx, iso.DB, aboutID)
	if about.label != "Our story" || !about.active || about.linkType != "page" {
		t.Fatalf("about link overwritten: %+v", about)
	}
	assertFreshExceptAbout(t, ctx, iso.DB)

	privacyID := legalSpec(t, "privacy").menuItemID
	if _, err := iso.DB.ExecContext(ctx, `UPDATE menu_items SET is_active = false WHERE id = $1`, privacyID); err != nil {
		t.Fatalf("hide privacy link: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed after hiding privacy: %v", err)
	}
	privacy := loadMenuItem(t, ctx, iso.DB, privacyID)
	if privacy.active || privacy.label != "Privacy" || privacy.linkType != "page" {
		t.Fatalf("hidden privacy link changed: %+v", privacy)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, privacyID); got != 1 {
		t.Fatalf("privacy rows = %d", got)
	}

	termsID := legalSpec(t, "terms").menuItemID
	termsBefore := loadMenuItem(t, ctx, iso.DB, termsID)
	if _, err := iso.DB.ExecContext(ctx, `UPDATE pages SET slug = 'terms-moved' WHERE id = $1`, termsBefore.linkTarget); err != nil {
		t.Fatalf("rename terms: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed after terms rename: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM pages WHERE slug = 'terms'`); got != 0 {
		t.Fatalf("renamed slug was recreated: %d", got)
	}
	terms := loadMenuItem(t, ctx, iso.DB, termsID)
	if terms.linkTarget != termsBefore.linkTarget || terms.label != "Terms" || terms.position != termsBefore.position {
		t.Fatalf("terms link changed after rename: before=%+v after=%+v", termsBefore, terms)
	}
	var movedSlug string
	if err := iso.DB.QueryRowContext(ctx, `SELECT slug FROM pages WHERE id = $1`, terms.linkTarget).Scan(&movedSlug); err != nil {
		t.Fatalf("moved terms page: %v", err)
	}
	if movedSlug != "terms-moved" {
		t.Fatalf("terms target slug = %s", movedSlug)
	}

	imprintID := legalSpec(t, "imprint").menuItemID
	if _, err := iso.DB.ExecContext(ctx, `UPDATE menu_items SET label = 'Impressum' WHERE id = $1`, imprintID); err != nil {
		t.Fatalf("rename imprint label: %v", err)
	}
	imprintBefore := loadMenuItem(t, ctx, iso.DB, imprintID)
	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM pages WHERE slug = 'imprint'`); err != nil {
		t.Fatalf("delete imprint page: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed after imprint delete: %v", err)
	}
	imprint := loadMenuItem(t, ctx, iso.DB, imprintID)
	if imprint.label != "Impressum" || imprint.position != imprintBefore.position || imprint.active != imprintBefore.active {
		t.Fatalf("imprint row was replaced: before=%+v after=%+v", imprintBefore, imprint)
	}
	if imprint.linkTarget == imprintBefore.linkTarget {
		t.Fatal("deleted imprint page was not retargeted")
	}
	assertPage(t, ctx, iso.DB, "imprint", "Imprint", legalPagePlaceholder, "pl", false)
	var imprintPageID string
	if err := iso.DB.QueryRowContext(ctx, `SELECT id::text FROM pages WHERE slug = 'imprint'`).Scan(&imprintPageID); err != nil {
		t.Fatalf("new imprint id: %v", err)
	}
	if imprint.linkTarget != imprintPageID {
		t.Fatalf("imprint target = %s, page = %s", imprint.linkTarget, imprintPageID)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, imprintID); got != 1 {
		t.Fatalf("imprint rows = %d", got)
	}

	parentID := "00000000-0000-4000-8000-000000000531"
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ($1, $2, NULL, 'Shop', 'url', 'https://example.com/shop', 40, true)
	`, parentID, footerMenuID); err != nil {
		t.Fatalf("insert parent: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `UPDATE menu_items SET parent_id = $2 WHERE id = $1`, aboutID, parentID); err != nil {
		t.Fatalf("nest about: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed with nested about: %v", err)
	}
	about = loadMenuItem(t, ctx, iso.DB, aboutID)
	if about.parentID != parentID || about.label != "Our story" {
		t.Fatalf("nested about changed: %+v", about)
	}
	if got := countQuery(t, ctx, iso.DB, `
		SELECT count(*) FROM menu_items WHERE link_type = 'page' AND link_target = $1
	`, about.linkTarget); got != 1 {
		t.Fatalf("about page links = %d", got)
	}

	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM menu_items WHERE id = $1`, aboutID); err != nil {
		t.Fatalf("delete about link: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed after deleting about link: %v", err)
	}
	about = loadMenuItem(t, ctx, iso.DB, aboutID)
	if about.label != "Merchant About" || about.linkType != "page" || !about.active || about.parentID != "" {
		t.Fatalf("recreated about link = %+v", about)
	}
	assertPage(t, ctx, iso.DB, "about", "Merchant About", "<p>Ours.</p>", "en", false)

	if _, err := iso.DB.ExecContext(ctx, `
		UPDATE menu_items SET link_type = 'url', link_target = 'https://example.com/privacy' WHERE id = $1
	`, privacyID); err != nil {
		t.Fatalf("retarget privacy: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed after privacy retarget: %v", err)
	}
	privacy = loadMenuItem(t, ctx, iso.DB, privacyID)
	if privacy.linkType != "url" || privacy.linkTarget != "https://example.com/privacy" || privacy.active {
		t.Fatalf("privacy retarget overwritten: %+v", privacy)
	}
	var privacyPageID string
	if err := iso.DB.QueryRowContext(ctx, `SELECT id::text FROM pages WHERE slug = 'privacy'`).Scan(&privacyPageID); err != nil {
		t.Fatalf("privacy page: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `
		SELECT count(*) FROM menu_items WHERE link_type = 'page' AND link_target = $1
	`, privacyPageID); got != 0 {
		t.Fatalf("privacy gained a page link: %d", got)
	}
}

func TestLegalPagesSeeder_PreexistingPageAndPositions(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ('00000000-0000-4000-8000-000000000611', 'about', 'O nas', '<p>Nasza.</p>', 'de', true, now(), now())
	`); err != nil {
		t.Fatalf("insert about: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ('00000000-0000-4000-8000-000000000612', $1, NULL, 'Existing', 'url', 'https://example.com', 10, true)
	`, footerMenuID); err != nil {
		t.Fatalf("insert existing item: %v", err)
	}

	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	assertPage(t, ctx, iso.DB, "about", "O nas", "<p>Nasza.</p>", "de", true)
	about := loadMenuItem(t, ctx, iso.DB, legalSpec(t, "about").menuItemID)
	if about.label != "O nas" {
		t.Fatalf("about label = %q", about.label)
	}
	wantPos := map[string]int{
		legalSpec(t, "about").menuItemID:   11,
		legalSpec(t, "privacy").menuItemID: 12,
		legalSpec(t, "terms").menuItemID:   13,
		legalSpec(t, "imprint").menuItemID: 14,
	}
	seen := map[int]bool{}
	for itemID, pos := range wantPos {
		row := loadMenuItem(t, ctx, iso.DB, itemID)
		if row.position != pos {
			t.Errorf("%s position = %d, want %d", itemID, row.position, pos)
		}
		if seen[row.position] {
			t.Errorf("duplicate position %d", row.position)
		}
		seen[row.position] = true
	}
	for _, slug := range []string{"privacy", "terms", "imprint"} {
		assertPage(t, ctx, iso.DB, slug, legalSpec(t, slug).title, legalPagePlaceholder, "pl", false)
	}
}

func TestLegalPagesSeeder_Concurrent(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	seeder := &LegalPagesSeeder{}
	seedParallel(t, ctx, deps, seeder)
	assertFreshLegalPages(t, ctx, iso.DB)
	before := legalSnapshot(t, ctx, iso.DB)

	seedParallel(t, ctx, deps, seeder)
	after := legalSnapshot(t, ctx, iso.DB)
	if before != after {
		t.Fatalf("concurrent re-seed changed rows\nbefore %s\nafter  %s", before, after)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM pages WHERE slug IN ('about', 'privacy', 'terms', 'imprint')`); got != 4 {
		t.Fatalf("pages = %d", got)
	}
}

func seedParallel(t *testing.T, ctx context.Context, deps Deps, seeder *LegalPagesSeeder) {
	t.Helper()
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- seeder.Seed(ctx, deps)
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("parallel seed: %v", err)
		}
	}
}

func assertFreshLegalPages(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	if got := countQuery(t, ctx, db, `SELECT count(*) FROM pages WHERE slug IN ('about', 'privacy', 'terms', 'imprint')`); got != 4 {
		t.Fatalf("pages = %d", got)
	}
	if got := countQuery(t, ctx, db, `
		SELECT count(*) FROM menu_items mi
		JOIN menus m ON m.id = mi.menu_id
		WHERE m.code = 'footer' AND mi.link_type = 'page'
	`); got != 4 {
		t.Fatalf("footer page links = %d", got)
	}
	positions := map[int]bool{}
	for i, spec := range legalPageSpecs() {
		assertPage(t, ctx, db, spec.slug, spec.title, legalPagePlaceholder, "pl", false)
		row := loadMenuItem(t, ctx, db, spec.menuItemID)
		if row.label != spec.title || row.linkType != "page" || !row.active || row.position != i {
			t.Fatalf("%s link = %+v, want position %d", spec.slug, row, i)
		}
		var pageID string
		if err := db.QueryRowContext(ctx, `SELECT id::text FROM pages WHERE slug = $1`, spec.slug).Scan(&pageID); err != nil {
			t.Fatalf("%s page id: %v", spec.slug, err)
		}
		if row.linkTarget != pageID {
			t.Fatalf("%s target = %s, page = %s", spec.slug, row.linkTarget, pageID)
		}
		if positions[row.position] {
			t.Fatalf("duplicate position %d", row.position)
		}
		positions[row.position] = true
	}
}

func assertFreshExceptAbout(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	for _, slug := range []string{"privacy", "terms", "imprint"} {
		spec := legalSpec(t, slug)
		assertPage(t, ctx, db, slug, spec.title, legalPagePlaceholder, "pl", false)
	}
}

func assertPage(t *testing.T, ctx context.Context, db *sql.DB, slug, title, content, language string, active bool) {
	t.Helper()
	var gotTitle, gotContent, gotLanguage string
	var gotActive bool
	err := db.QueryRowContext(ctx, `
		SELECT title, content, language, is_active FROM pages WHERE slug = $1
	`, slug).Scan(&gotTitle, &gotContent, &gotLanguage, &gotActive)
	if err != nil {
		t.Fatalf("page %s: %v", slug, err)
	}
	if gotTitle != title || gotContent != content || gotLanguage != language || gotActive != active {
		t.Fatalf("page %s = title %q content %q language %q active %v", slug, gotTitle, gotContent, gotLanguage, gotActive)
	}
}

type menuRow struct {
	label, linkType, linkTarget, parentID string
	position                              int
	active                                bool
}

func loadMenuItem(t *testing.T, ctx context.Context, db *sql.DB, itemID string) menuRow {
	t.Helper()
	var row menuRow
	var parent sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT label, link_type, link_target, parent_id, position, is_active
		FROM menu_items WHERE id = $1
	`, itemID).Scan(&row.label, &row.linkType, &row.linkTarget, &parent, &row.position, &row.active)
	if err != nil {
		t.Fatalf("menu item %s: %v", itemID, err)
	}
	row.parentID = parent.String
	return row
}

func legalSnapshot(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT p.slug, p.title, p.content, p.language, p.is_active::text,
		       mi.id::text, mi.label, mi.link_type, mi.link_target, mi.position::text, mi.is_active::text
		FROM pages p
		JOIN menu_items mi ON mi.link_type = 'page' AND mi.link_target = p.id::text
		WHERE p.slug IN ('about', 'privacy', 'terms', 'imprint')
		ORDER BY p.slug, mi.id
	`)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	defer rows.Close()
	var out string
	n := 0
	for rows.Next() {
		var slug, title, content, language, pageActive, itemID, label, linkType, target, position, itemActive string
		if err := rows.Scan(&slug, &title, &content, &language, &pageActive, &itemID, &label, &linkType, &target, &position, &itemActive); err != nil {
			t.Fatalf("snapshot scan: %v", err)
		}
		out += slug + "|" + title + "|" + content + "|" + language + "|" + pageActive + "|" + itemID + "|" + label + "|" + linkType + "|" + target + "|" + position + "|" + itemActive + "\n"
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("snapshot rows: %v", err)
	}
	if n != 4 {
		t.Fatalf("snapshot rows = %d", n)
	}
	return out
}

func assertNoParentCycle(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT id::text, parent_id::text FROM menu_items`)
	if err != nil {
		t.Fatalf("parents: %v", err)
	}
	defer rows.Close()
	parentOf := map[string]string{}
	for rows.Next() {
		var id string
		var parent sql.NullString
		if err := rows.Scan(&id, &parent); err != nil {
			t.Fatalf("scan parent: %v", err)
		}
		parentOf[id] = parent.String
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("parents: %v", err)
	}
	for start := range parentOf {
		seen := map[string]struct{}{}
		current := start
		for current != "" {
			if _, ok := seen[current]; ok {
				t.Fatalf("parent cycle at %s", current)
			}
			seen[current] = struct{}{}
			current = parentOf[current]
		}
	}
}

func countQuery(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func legalSpec(t *testing.T, slug string) legalPageSpec {
	t.Helper()
	for _, spec := range legalPageSpecs() {
		if spec.slug == slug {
			return spec
		}
	}
	t.Fatalf("no legal spec %s", slug)
	return legalPageSpec{}
}

func TestLegalPagesSeeder_PreexistingPageLinkSurvivesDelete(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	const pageID = "00000000-0000-4000-8000-000000000721"
	const itemID = "00000000-0000-4000-8000-000000000722"
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, 'about', 'O nas', '<p>Nasza.</p>', 'pl', true, now(), now())
	`, pageID); err != nil {
		t.Fatalf("insert page: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ($1, $2, NULL, 'O nas', 'page', $3, 3, true)
	`, itemID, footerMenuID, pageID); err != nil {
		t.Fatalf("insert link: %v", err)
	}

	seeder := &LegalPagesSeeder{}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	aboutReserved := legalSpec(t, "about").menuItemID
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, aboutReserved); got != 0 {
		t.Fatalf("reserved about row inserted beside an existing link: %d", got)
	}
	first := loadMenuItem(t, ctx, iso.DB, itemID)
	if first.label != "O nas" || !strings.EqualFold(first.linkTarget, pageID) {
		t.Fatalf("existing link changed: %+v", first)
	}

	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM pages WHERE id = $1`, pageID); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed after delete: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, aboutReserved); got != 1 {
		t.Fatalf("reserved about row = %d", got)
	}
	stale := loadMenuItem(t, ctx, iso.DB, itemID)
	if stale.label != "O nas" || !strings.EqualFold(stale.linkTarget, pageID) {
		t.Fatalf("stale about link changed: %+v", stale)
	}
	reserved := loadMenuItem(t, ctx, iso.DB, aboutReserved)
	if reserved.linkTarget == "" || strings.EqualFold(reserved.linkTarget, pageID) {
		t.Fatalf("reserved about row = %+v", reserved)
	}
	assertPage(t, ctx, iso.DB, "about", "About", legalPagePlaceholder, "pl", false)
}

func TestLegalPagesSeeder_LeavesUnrelatedStalePageLink(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	const saleID = "00000000-0000-4000-8000-000000000761"
	const deadPage = "00000000-0000-4000-8000-000000000762"
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ($1, $2, NULL, 'Sale', 'page', $3, 0, true)
	`, saleID, footerMenuID, deadPage); err != nil {
		t.Fatalf("insert sale: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	sale := loadMenuItem(t, ctx, iso.DB, saleID)
	if sale.label != "Sale" || !strings.EqualFold(sale.linkTarget, deadPage) {
		t.Fatalf("sale link changed: %+v", sale)
	}
	aboutID := legalSpec(t, "about").menuItemID
	about := loadMenuItem(t, ctx, iso.DB, aboutID)
	var aboutPage string
	if err := iso.DB.QueryRowContext(ctx, `SELECT id::text FROM pages WHERE slug = 'about'`).Scan(&aboutPage); err != nil {
		t.Fatalf("about page: %v", err)
	}
	if !strings.EqualFold(about.linkTarget, aboutPage) || about.label != "About" {
		t.Fatalf("about row = %+v, page %s", about, aboutPage)
	}
}

func TestLegalPagesSeeder_LiftsChildrenOfDeadNonReservedLink(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	const (
		pageID    = "00000000-0000-4000-8000-000000000781"
		columnID  = "00000000-0000-4000-8000-000000000782"
		deadID    = "00000000-0000-4000-8000-000000000783"
		childID   = "00000000-0000-4000-8000-000000000784"
		saleID    = "00000000-0000-4000-8000-000000000785"
		saleChild = "00000000-0000-4000-8000-000000000786"
		salePage  = "00000000-0000-4000-8000-000000000787"
	)
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, 'about', 'O nas', '<p>Nasza.</p>', 'pl', true, now(), now())
	`, pageID); err != nil {
		t.Fatalf("insert page: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES
			($1, $6, NULL, 'Column', 'url', 'https://example.com/column', 0, true),
			($2, $6, $1, 'O nas', 'page', $7, 1, true),
			($3, $6, $2, 'Sub', 'url', 'https://example.com/sub', 0, true),
			($4, $6, NULL, 'Sale', 'page', $8, 2, true),
			($5, $6, $4, 'Sale child', 'url', 'https://example.com/sale', 0, true)
	`, columnID, deadID, childID, saleID, saleChild, footerMenuID, pageID, salePage); err != nil {
		t.Fatalf("insert menu: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM pages WHERE id = $1`, pageID); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}

	dead := loadMenuItem(t, ctx, iso.DB, deadID)
	if dead.label != "O nas" || !strings.EqualFold(dead.linkTarget, pageID) || dead.parentID != columnID {
		t.Fatalf("dead about link changed: %+v", dead)
	}
	child := loadMenuItem(t, ctx, iso.DB, childID)
	if child.parentID != columnID || child.label != "Sub" {
		t.Fatalf("submenu stayed under the dead item: %+v", child)
	}
	sale := loadMenuItem(t, ctx, iso.DB, saleID)
	if sale.label != "Sale" || !strings.EqualFold(sale.linkTarget, salePage) {
		t.Fatalf("sale target changed: %+v", sale)
	}
	saleRow := loadMenuItem(t, ctx, iso.DB, saleChild)
	if saleRow.parentID != "" || saleRow.label != "Sale child" {
		t.Fatalf("sale child = %+v", saleRow)
	}
	reserved := loadMenuItem(t, ctx, iso.DB, legalSpec(t, "about").menuItemID)
	if reserved.parentID != "" || strings.EqualFold(reserved.linkTarget, pageID) {
		t.Fatalf("reserved about row = %+v", reserved)
	}
	assertNoParentCycle(t, ctx, iso.DB)
}

func TestLegalPagesSeeder_DropDoesNotCycleWhenReplacementIsNested(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	reserved := legalSpec(t, "about").menuItemID
	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM pages WHERE slug = 'about'`); err != nil {
		t.Fatalf("delete about: %v", err)
	}
	const (
		pageID  = "00000000-0000-4000-8000-000000000771"
		childID = "00000000-0000-4000-8000-000000000772"
		otherID = "00000000-0000-4000-8000-000000000773"
	)
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, 'about', 'Kept', '<p>Kept.</p>', 'pl', true, now(), now())
	`, pageID); err != nil {
		t.Fatalf("insert replacement: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES
			($1, $4, $5, 'Child', 'url', 'https://example.com/child', 0, true),
			($2, $4, $1, 'Nested about', 'page', $3, 1, true)
	`, childID, otherID, pageID, footerMenuID, reserved); err != nil {
		t.Fatalf("insert subtree: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, reserved); got != 0 {
		t.Fatalf("reserved row remained: %d", got)
	}
	child := loadMenuItem(t, ctx, iso.DB, childID)
	other := loadMenuItem(t, ctx, iso.DB, otherID)
	if child.parentID != "" || child.label != "Child" {
		t.Fatalf("child = %+v", child)
	}
	if other.parentID != childID || !strings.EqualFold(other.linkTarget, pageID) {
		t.Fatalf("nested replacement = %+v", other)
	}
	assertNoParentCycle(t, ctx, iso.DB)
}

func TestLegalPagesSeeder_ReservedRowYieldsToExistingReplacement(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	seeder := &LegalPagesSeeder{}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM pages WHERE slug = 'about'`); err != nil {
		t.Fatalf("delete about: %v", err)
	}
	const pageID = "00000000-0000-4000-8000-000000000731"
	const otherID = "00000000-0000-4000-8000-000000000732"
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, 'about', 'Kept', '<p>Kept.</p>', 'pl', true, now(), now())
	`, pageID); err != nil {
		t.Fatalf("insert replacement: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ($1, $2, NULL, 'Kept', 'page', $3, 9, true)
	`, otherID, footerMenuID, pageID); err != nil {
		t.Fatalf("insert replacement link: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed with two about links: %v", err)
	}
	reserved := legalSpec(t, "about").menuItemID
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, reserved); got != 0 {
		t.Fatalf("dangling reserved row remained: %d", got)
	}
	other := loadMenuItem(t, ctx, iso.DB, otherID)
	if other.label != "Kept" || !strings.EqualFold(other.linkTarget, pageID) {
		t.Fatalf("replacement link changed: %+v", other)
	}
	if got := countQuery(t, ctx, iso.DB, `
		SELECT count(*) FROM menu_items
		WHERE menu_id = $1 AND link_type = 'page' AND lower(link_target) = lower($2)
	`, footerMenuID, pageID); got != 1 {
		t.Fatalf("links to replacement = %d", got)
	}
	assertPage(t, ctx, iso.DB, "about", "Kept", "<p>Kept.</p>", "pl", true)
}

func TestLegalPagesSeeder_RetargetedRowDoesNotRecreateSlug(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	privacyID := legalSpec(t, "privacy").menuItemID
	if _, err := iso.DB.ExecContext(ctx, `
		UPDATE menu_items SET link_type = 'url', link_target = 'https://example.com/privacy' WHERE id = $1
	`, privacyID); err != nil {
		t.Fatalf("retarget: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `DELETE FROM pages WHERE slug = 'privacy'`); err != nil {
		t.Fatalf("delete privacy: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM pages WHERE slug = 'privacy'`); got != 0 {
		t.Fatalf("privacy slug recreated: %d", got)
	}
	row := loadMenuItem(t, ctx, iso.DB, privacyID)
	if row.linkType != "url" || row.linkTarget != "https://example.com/privacy" {
		t.Fatalf("privacy row changed: %+v", row)
	}
}

func TestLegalPagesSeeder_ReservedIDOnAnotherMenu(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	var headerID string
	if err := iso.DB.QueryRowContext(ctx, `SELECT id::text FROM menus WHERE code = 'header'`).Scan(&headerID); err != nil {
		t.Fatalf("header: %v", err)
	}
	const pageID = "00000000-0000-4000-8000-000000000741"
	reserved := legalSpec(t, "about").menuItemID
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, 'about', 'O nas', '<p>Nasza.</p>', 'pl', true, now(), now())
	`, pageID); err != nil {
		t.Fatalf("insert page: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ($1, $2, NULL, 'Header about', 'page', $3, 0, true)
	`, reserved, headerID, pageID); err != nil {
		t.Fatalf("insert header item: %v", err)
	}
	seeder := &LegalPagesSeeder{}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	header := loadMenuItem(t, ctx, iso.DB, reserved)
	if header.label != "Header about" || !strings.EqualFold(header.linkTarget, pageID) {
		t.Fatalf("header row changed: %+v", header)
	}
	var footerID string
	if err := iso.DB.QueryRowContext(ctx, `
		SELECT id::text FROM menu_items
		WHERE menu_id = $1 AND link_type = 'page' AND lower(link_target) = lower($2)
	`, footerMenuID, pageID).Scan(&footerID); err != nil {
		t.Fatalf("footer link: %v", err)
	}
	if footerID == reserved {
		t.Fatal("footer reused the header row id")
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `
		SELECT count(*) FROM menu_items
		WHERE menu_id = $1 AND link_type = 'page' AND lower(link_target) = lower($2)
	`, footerMenuID, pageID); got != 1 {
		t.Fatalf("footer about links = %d", got)
	}
}

func TestLegalPagesSeeder_PageTargetCase(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}
	const pageID = "00000000-0000-4000-8000-000000000751"
	const itemID = "00000000-0000-4000-8000-000000000752"
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, 'about', 'O nas', '<p>Nasza.</p>', 'pl', true, now(), now())
	`, pageID); err != nil {
		t.Fatalf("insert page: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		VALUES ($1, $2, NULL, 'O nas', 'page', upper($3::text), 1, true)
	`, itemID, footerMenuID, pageID); err != nil {
		t.Fatalf("insert link: %v", err)
	}
	if err := (&LegalPagesSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := countQuery(t, ctx, iso.DB, `
		SELECT count(*) FROM menu_items
		WHERE menu_id = $1 AND link_type = 'page' AND lower(link_target) = lower($2)
	`, footerMenuID, pageID); got != 1 {
		t.Fatalf("case-folded about links = %d", got)
	}
	if got := countQuery(t, ctx, iso.DB, `SELECT count(*) FROM menu_items WHERE id = $1`, legalSpec(t, "about").menuItemID); got != 0 {
		t.Fatalf("reserved row inserted for a different-case target: %d", got)
	}
}
