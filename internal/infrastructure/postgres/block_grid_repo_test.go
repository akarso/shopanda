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

// PR-1918f2: the content blocks grid filters, sorts and pages on the server;
// the batch is all or nothing and leaves blocks already in that state alone.
func TestContentBlockRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewContentBlockRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(title string, typ cms.BlockType, active bool, updated time.Time) string {
		t.Helper()
		bid := id.New()
		mustExec(t, db, `INSERT INTO content_blocks (id, title, block_type, config, is_active, created_at, updated_at) VALUES ($1, $2, $3, '{"headline":"x"}', $4, $5, $5)`,
			bid, title+" "+tag, string(typ), active, updated)
		t.Cleanup(func() { db.Exec(`DELETE FROM content_blocks WHERE id = $1`, bid) })
		return bid
	}
	a := add("About us", cms.BlockTypeHero, true, base.Add(3*time.Hour)) // latest: updated order is not title order
	b := add("beta_%", cms.BlockTypeRichText, false, base.Add(time.Hour))
	c := add("Contact", cms.BlockTypeHero, true, base.Add(2*time.Hour))
	d := add("delta", cms.BlockTypeProductCarousel, true, base.Add(2*time.Hour))
	order := func(x, y string) (string, string) {
		if y < x {
			return y, x
		}
		return x, y
	}
	cdLo, cdHi := order(c, d) // same updated_at

	list := func(f cms.BlockGridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Title == "" {
			f.Title = tag
		}
		rows, err := repo.ListBlockGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListBlockGrid(%+v): %v", f, err)
		}
		n, err := repo.CountBlockGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID())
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

	eq("updated asc", list(cms.BlockGridFilter{}), b, cdLo, cdHi, a)
	eq("updated desc", list(cms.BlockGridFilter{Desc: true}), a, cdHi, cdLo, b)
	eq("title asc, case ignored", list(cms.BlockGridFilter{Sort: cms.BlockSortTitle}), a, b, c, d)
	eq("title desc", list(cms.BlockGridFilter{Sort: cms.BlockSortTitle, Desc: true}), d, c, b, a)
	eq("page", list(cms.BlockGridFilter{Offset: 1, Limit: 2}), cdLo, cdHi)
	if n, err := repo.CountBlockGrid(ctx, cms.BlockGridFilter{Title: tag, Offset: 1, Limit: 2}); err != nil || n != 4 {
		t.Fatalf("count ignores paging: %d %v", n, err)
	}
	eq("title part, case ignored, trimmed", list(cms.BlockGridFilter{Title: "  CONTACT " + tag + " "}), c)
	eq("title % literal", list(cms.BlockGridFilter{Title: "_% " + tag}), b)
	eq("title _ literal", list(cms.BlockGridFilter{Title: "t_ " + tag}))
	eq("type", list(cms.BlockGridFilter{Type: cms.BlockTypeHero}), c, a)
	eq("type and status", list(cms.BlockGridFilter{Type: cms.BlockTypeRichText, Active: &yes}))
	eq("enabled", list(cms.BlockGridFilter{Active: &yes}), cdLo, cdHi, a)
	eq("disabled", list(cms.BlockGridFilter{Active: &no}), b)

	rows, err := repo.ListBlockGrid(ctx, cms.BlockGridFilter{Title: "about us " + tag, Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].Title() != "About us "+tag || rows[0].BlockType() != cms.BlockTypeHero ||
		rows[0].Config()["headline"] != "x" || !rows[0].IsActive() || !rows[0].UpdatedAt().Equal(base.Add(3*time.Hour)) {
		t.Fatalf("row: %+v %v", rows, err)
	}
	for _, f := range []cms.BlockGridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListBlockGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListBlockGrid(ctx, cms.BlockGridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}

	// Batch: an unknown id refuses the batch and nothing is written.
	unknown := id.New()
	_, err = repo.SetBlocksActive(ctx, []string{c, unknown}, false)
	var refused *cms.BlockBatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 1 || refused.Rows[0] != (cms.BlockBatchRowError{BlockID: unknown, Message: "block not found"}) {
		t.Fatalf("unknown: %v", err)
	}
	eq("nothing written", list(cms.BlockGridFilter{Active: &no}), b)

	changed, err := repo.SetBlocksActive(ctx, []string{c, b, a}, false)
	if err != nil || strings.Join(changed, ",") != c+","+a {
		t.Fatalf("changed = %v %v", changed, err)
	}
	acLo, acHi := order(a, c) // both changed: the same new updated_at
	eq("disabled now", list(cms.BlockGridFilter{Active: &no}), b, acLo, acHi)
	if blk, _ := repo.FindByID(ctx, b); !blk.UpdatedAt().Equal(base.Add(time.Hour)) {
		t.Fatalf("a block already in that state is not touched: %v", blk.UpdatedAt())
	}
	if blk, _ := repo.FindByID(ctx, c); !blk.UpdatedAt().After(base.Add(3 * time.Hour)) {
		t.Fatalf("a changed block gets a new updated date: %v", blk.UpdatedAt())
	}
	changed, err = repo.SetBlocksActive(ctx, []string{b, d}, true)
	if err != nil || strings.Join(changed, ",") != b {
		t.Fatalf("enable: %v %v", changed, err)
	}
	eq("enabled again", list(cms.BlockGridFilter{Active: &yes}), d, b)
	changed, err = repo.SetBlocksActive(ctx, []string{d}, true)
	if err != nil || len(changed) != 0 {
		t.Fatalf("nothing to change: %v %v", changed, err)
	}
}
