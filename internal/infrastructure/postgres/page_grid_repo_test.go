package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918f: title and slug search, status, both sorts both ways with stable
// ties, and batch publish/unpublish returning the changed pages.
func TestPageRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewPageRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(title, slug string, active bool, updated time.Time) string {
		t.Helper()
		pid := id.New()
		mustExec(t, db, `INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at) VALUES ($1, $2, $3, '<p>x</p>', 'en', $4, $5, $5)`,
			pid, slug+"-"+tag, title+" "+tag, active, updated)
		t.Cleanup(func() { db.Exec(`DELETE FROM pages WHERE id = $1`, pid) })
		return pid
	}
	a := add("About us", "about", true, base.Add(3*time.Hour)) // latest: updated order is not title order
	b := add("beta_%", "beta", false, base.Add(time.Hour))
	c := add("Contact", "contact", true, base.Add(2*time.Hour))
	d := add("delta", "delta", true, base.Add(2*time.Hour))
	order := func(x, y string) (string, string) {
		if y < x {
			return y, x
		}
		return x, y
	}
	cdLo, cdHi := order(c, d) // same updated_at

	list := func(f cms.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Title == "" {
			f.Title = tag
		}
		rows, err := repo.ListPageGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListPageGrid(%+v): %v", f, err)
		}
		n, err := repo.CountPageGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		out := []string{}
		for _, p := range rows {
			out = append(out, p.ID())
		}
		return out
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}
	yes, no := true, false

	eq("updated asc", list(cms.GridFilter{}), b, cdLo, cdHi, a)
	eq("updated desc", list(cms.GridFilter{Desc: true}), a, cdHi, cdLo, b)
	eq("title asc, case ignored", list(cms.GridFilter{Sort: cms.SortTitle}), a, b, c, d)
	eq("title desc", list(cms.GridFilter{Sort: cms.SortTitle, Desc: true}), d, c, b, a)
	eq("page", list(cms.GridFilter{Offset: 1, Limit: 2}), cdLo, cdHi)
	eq("title part, case ignored, trimmed", list(cms.GridFilter{Title: "  CONTACT " + tag + " "}), c)
	eq("title % literal", list(cms.GridFilter{Title: "_% " + tag}), b)
	eq("title _ literal", list(cms.GridFilter{Title: "t_ " + tag}))
	eq("slug part, case ignored, trimmed", list(cms.GridFilter{Slug: " DELTA-" + tag + " "}), d)
	eq("slug _ literal", list(cms.GridFilter{Slug: "a_" + tag}))
	eq("slug part matches two", list(cms.GridFilter{Slug: "a-" + tag}), b, d)
	eq("published", list(cms.GridFilter{Active: &yes}), cdLo, cdHi, a)
	eq("draft", list(cms.GridFilter{Active: &no}), b)

	rows, err := repo.ListPageGrid(ctx, cms.GridFilter{Slug: "about-" + tag, Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].Title() != "About us "+tag || rows[0].Content() != "<p>x</p>" || rows[0].Language() != "en" ||
		!rows[0].IsActive() || !rows[0].UpdatedAt().Equal(base.Add(3*time.Hour)) || !rows[0].CreatedAt().Equal(base.Add(3*time.Hour)) {
		t.Fatalf("row: %+v %v", rows, err)
	}
	for _, f := range []cms.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListPageGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListPageGrid(ctx, cms.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}

	// Batch: an unknown id refuses the batch and nothing is written.
	unknown := id.New()
	_, err = repo.SetPagesActive(ctx, []string{c, unknown}, false)
	var refused *cms.BatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 1 || refused.Rows[0] != (cms.BatchRowError{PageID: unknown, Message: "page not found"}) {
		t.Fatalf("unknown: %v", err)
	}
	eq("nothing written", list(cms.GridFilter{Active: &no}), b)

	changed, err := repo.SetPagesActive(ctx, []string{c, b, a}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 2 || changed[0].ID() != c || changed[1].ID() != a || changed[0].IsActive() || changed[0].Slug() != "contact-"+tag ||
		changed[0].Title() != "Contact "+tag || !changed[0].UpdatedAt().After(base.Add(2*time.Hour)) {
		t.Fatalf("changed = %+v", changed)
	}
	acLo, acHi := order(a, c) // both changed: the same new updated_at
	eq("unpublished", list(cms.GridFilter{Active: &no}), b, acLo, acHi)
	if p, _ := repo.FindByID(ctx, b); !p.UpdatedAt().Equal(base.Add(time.Hour)) {
		t.Fatalf("a page already in that state is not touched: %v", p.UpdatedAt())
	}
	changed, err = repo.SetPagesActive(ctx, []string{b, d}, true)
	if err != nil || len(changed) != 1 || changed[0].ID() != b || !changed[0].IsActive() {
		t.Fatalf("publish: %+v %v", changed, err)
	}
	eq("published again", list(cms.GridFilter{Active: &yes}), d, b)
}
