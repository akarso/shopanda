package seed

import (
	"context"
	"testing"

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
		{slug: "about", title: "About"},
		{slug: "privacy", title: "Privacy"},
		{slug: "terms", title: "Terms"},
		{slug: "imprint", title: "Imprint"},
	}
	if len(specs) != len(want) {
		t.Fatalf("len = %d, want %d", len(specs), len(want))
	}
	for i := range want {
		if specs[i] != want[i] {
			t.Errorf("spec[%d] = %+v, want %+v", i, specs[i], want[i])
		}
	}
	if legalPagePlaceholder != "<p>Replace this with your legal text.</p>" {
		t.Fatalf("placeholder = %q", legalPagePlaceholder)
	}
}

func TestLegalPagesSeeder_IdempotentAndPreservesEdits(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{})
	ctx := context.Background()
	deps := Deps{DB: iso.DB, Logger: &silentSeedLogger{}}
	seeder := &LegalPagesSeeder{}

	if err := seeder.Seed(ctx, deps); err == nil {
		t.Fatal("expected error when no default store exists")
	}

	if err := (&StoreSeeder{}).Seed(ctx, deps); err != nil {
		t.Fatalf("store seed: %v", err)
	}

	if _, err := iso.DB.ExecContext(ctx, `UPDATE menus SET code = 'footer-hidden' WHERE code = 'footer'`); err != nil {
		t.Fatalf("hide footer: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err == nil {
		t.Fatal("expected error when footer menu is missing")
	}
	var pagesBefore int
	if err := iso.DB.QueryRowContext(ctx, `SELECT count(*) FROM pages`).Scan(&pagesBefore); err != nil {
		t.Fatalf("count pages: %v", err)
	}
	if pagesBefore != 0 {
		t.Fatalf("pages inserted without footer menu: %d", pagesBefore)
	}
	if _, err := iso.DB.ExecContext(ctx, `UPDATE menus SET code = 'footer' WHERE code = 'footer-hidden'`); err != nil {
		t.Fatalf("restore footer: %v", err)
	}

	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	assertLegalSeed(t, ctx, iso, "pl", map[string]string{
		"about":   "About",
		"privacy": "Privacy",
		"terms":   "Terms",
		"imprint": "Imprint",
	})

	if _, err := iso.DB.ExecContext(ctx, `
		UPDATE pages SET title = 'Merchant About', content = '<p>Ours.</p>', language = 'en' WHERE slug = 'about'
	`); err != nil {
		t.Fatalf("edit page: %v", err)
	}
	if _, err := iso.DB.ExecContext(ctx, `
		UPDATE menu_items SET label = 'Our story'
		WHERE link_type = 'page' AND link_target = (SELECT id::text FROM pages WHERE slug = 'about')
	`); err != nil {
		t.Fatalf("edit menu: %v", err)
	}

	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	assertLegalSeed(t, ctx, iso, "pl", map[string]string{
		"about":   "Our story",
		"privacy": "Privacy",
		"terms":   "Terms",
		"imprint": "Imprint",
	})

	var title, content, language string
	if err := iso.DB.QueryRowContext(ctx, `SELECT title, content, language FROM pages WHERE slug = 'about'`).Scan(&title, &content, &language); err != nil {
		t.Fatalf("read about: %v", err)
	}
	if title != "Merchant About" || content != "<p>Ours.</p>" || language != "en" {
		t.Fatalf("about overwritten: title=%q content=%q language=%q", title, content, language)
	}

	if _, err := iso.DB.ExecContext(ctx, `
		DELETE FROM menu_items
		WHERE link_type = 'page' AND link_target = (SELECT id::text FROM pages WHERE slug = 'terms')
	`); err != nil {
		t.Fatalf("delete terms link: %v", err)
	}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("third seed: %v", err)
	}
	assertLegalSeed(t, ctx, iso, "pl", map[string]string{
		"about":   "Our story",
		"privacy": "Privacy",
		"terms":   "Terms",
		"imprint": "Imprint",
	})
}

func assertLegalSeed(t *testing.T, ctx context.Context, iso *harness.Isolated, storeLanguage string, labels map[string]string) {
	t.Helper()
	var pageCount, linkCount int
	if err := iso.DB.QueryRowContext(ctx, `
		SELECT count(*) FROM pages WHERE slug IN ('about', 'privacy', 'terms', 'imprint')
	`).Scan(&pageCount); err != nil {
		t.Fatalf("count pages: %v", err)
	}
	if pageCount != 4 {
		t.Fatalf("page count = %d, want 4", pageCount)
	}
	if err := iso.DB.QueryRowContext(ctx, `
		SELECT count(*) FROM menu_items mi
		JOIN menus m ON m.id = mi.menu_id
		WHERE m.code = 'footer' AND mi.link_type = 'page'
	`).Scan(&linkCount); err != nil {
		t.Fatalf("count links: %v", err)
	}
	if linkCount != 4 {
		t.Fatalf("footer page links = %d, want 4", linkCount)
	}

	rows, err := iso.DB.QueryContext(ctx, `
		SELECT p.slug, p.title, p.content, p.language, mi.label
		FROM pages p
		JOIN menu_items mi ON mi.link_type = 'page' AND mi.link_target = p.id::text
		JOIN menus m ON m.id = mi.menu_id AND m.code = 'footer'
		WHERE p.slug IN ('about', 'privacy', 'terms', 'imprint')
		ORDER BY p.slug
	`)
	if err != nil {
		t.Fatalf("query seed: %v", err)
	}
	defer rows.Close()

	seen := map[string]bool{}
	for rows.Next() {
		var slug, title, content, language, label string
		if err := rows.Scan(&slug, &title, &content, &language, &label); err != nil {
			t.Fatalf("scan: %v", err)
		}
		seen[slug] = true
		wantLabel, ok := labels[slug]
		if !ok {
			t.Fatalf("unexpected slug %s", slug)
		}
		if label != wantLabel {
			t.Errorf("%s label = %q, want %q", slug, label, wantLabel)
		}
		if slug == "about" && title == "Merchant About" {
			continue
		}
		if title == "" {
			t.Errorf("%s empty title", slug)
		}
		if slug != "about" {
			if content != legalPagePlaceholder {
				t.Errorf("%s content = %q", slug, content)
			}
			if language != storeLanguage {
				t.Errorf("%s language = %q, want %q", slug, language, storeLanguage)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(seen) != 4 {
		t.Fatalf("joined rows = %d, want 4", len(seen))
	}
}
