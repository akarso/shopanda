package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918f3: the media library grid filters by type, sorts by name, size
// and upload date (ties by id) and counts; the default stays newest first.
func TestAssetRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(name, mime string, size int64, created time.Time) string {
		t.Helper()
		a, err := media.NewAsset(id.New(), "/uploads/"+tag+name, tag+name, mime, size)
		if err != nil {
			t.Fatal(err)
		}
		a.CreatedAt = created
		if err := repo.Save(ctx, &a); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec(`DELETE FROM assets WHERE id = $1`, a.ID) })
		return a.ID
	}
	// Names, sizes and dates in three different orders.
	a := add("a-photo.png", "image/png", 300, base.Add(2*time.Hour))
	b := add("B-manual.pdf", "application/pdf", 100, base)
	c := add("c-pack.zip", "application/zip", 200, base.Add(3*time.Hour))
	d := add("d-icon.ico", "image/x-icon", 200, base.Add(time.Hour))
	order := func(x, y string) (string, string) {
		if y < x {
			return y, x
		}
		return x, y
	}
	cdLo, cdHi := order(c, d) // same size

	list := func(f media.ListFilter) []string {
		t.Helper()
		f.Search = tag
		if f.Limit == 0 {
			f.Limit = 100
		}
		rows, err := repo.List(ctx, f)
		if err != nil {
			t.Fatalf("List(%+v): %v", f, err)
		}
		n, err := repo.Count(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}

	eq("default: newest first", list(media.ListFilter{}), c, a, d, b)
	eq("default ignores Desc", list(media.ListFilter{Desc: true}), c, a, d, b)
	eq("uploaded asc", list(media.ListFilter{Sort: media.SortCreatedAt}), b, d, a, c)
	eq("uploaded desc", list(media.ListFilter{Sort: media.SortCreatedAt, Desc: true}), c, a, d, b)
	eq("name asc, case ignored", list(media.ListFilter{Sort: media.SortFilename}), a, b, c, d)
	eq("name desc", list(media.ListFilter{Sort: media.SortFilename, Desc: true}), d, c, b, a)
	eq("size asc, ties by id", list(media.ListFilter{Sort: media.SortSize}), b, cdLo, cdHi, a)
	eq("size desc", list(media.ListFilter{Sort: media.SortSize, Desc: true}), a, cdHi, cdLo, b)
	eq("page", list(media.ListFilter{Sort: media.SortSize, Offset: 1, Limit: 2}), cdLo, cdHi)
	if n, err := repo.Count(ctx, media.ListFilter{Search: tag, Offset: 1, Limit: 2}); err != nil || n != 4 {
		t.Fatalf("count ignores paging: %d %v", n, err)
	}
	eq("images (the favicon too)", list(media.ListFilter{Type: media.TypeImage}), a, d)
	eq("pdf", list(media.ListFilter{Type: media.TypePDF}), b)
	eq("zip", list(media.ListFilter{Type: media.TypeZIP}), c)
	eq("type with the name search", list(media.ListFilter{Type: media.TypePDF}), b)
}

// PR-1918f3: store logos and favicons by media id, hero blocks by image id
// or URL; other block types and other files do not count.
func TestMediaUsageRepo_ListAssetUses(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewMediaUsageRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := postgres.NewMediaUsageRepo(nil); err == nil {
		t.Fatal("nil db: want error")
	}
	assets, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	newAsset := func(name string) string {
		t.Helper()
		a := mustNewAsset(t, tag+name)
		if err := assets.Save(ctx, a); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec(`DELETE FROM assets WHERE id = $1`, a.ID) })
		return a.ID
	}
	logo, other := newAsset("logo.png"), newAsset("other.png")
	store := func(name string) string {
		t.Helper()
		sid := "st-" + id.New()[:8]
		mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,$2,'PLN','PL')", sid, name+" "+tag)
		t.Cleanup(func() { db.Exec(`DELETE FROM stores WHERE id = $1`, sid) })
		return sid
	}
	main, second := store("Main"), store("Second")
	mustExec(t, db, "INSERT INTO store_site_identities (store_id, logo_media_id, favicon_media_id) VALUES ($1, $2, $2)", main, logo)
	mustExec(t, db, "INSERT INTO store_site_identities (store_id, logo_media_id) VALUES ($1, $2)", second, other)
	block := func(title, typ, config string) {
		t.Helper()
		bid := id.New()
		mustExec(t, db, "INSERT INTO content_blocks (id, title, block_type, config) VALUES ($1, $2, $3, $4)", bid, title+" "+tag, typ, config)
		t.Cleanup(func() { db.Exec(`DELETE FROM content_blocks WHERE id = $1`, bid) })
	}
	block("Spring", "hero", `{"headline":"x","image_asset_id":"`+logo+`"}`)
	block("Autumn", "hero", `{"headline":"x","image_url":"/media/uploads/logo.png"}`)
	block("Text", "rich_text", `{"body":"<p>x</p>","image_asset_id":"`+logo+`"}`)
	block("Blank", "hero", `{"headline":"x","image_asset_id":"","image_url":""}`)
	block("Elsewhere", "hero", `{"headline":"x","image_asset_id":"`+other+`"}`)

	uses, err := repo.ListAssetUses(ctx, logo, "/media/uploads/logo.png", 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []media.AssetUse{
		{Kind: media.UseStoreLogo, Name: "Main " + tag},
		{Kind: media.UseStoreFavicon, Name: "Main " + tag},
		{Kind: media.UseHeroBlock, Name: "Autumn " + tag},
		{Kind: media.UseHeroBlock, Name: "Spring " + tag},
	}
	if len(uses) != len(want) {
		t.Fatalf("uses = %+v", uses)
	}
	for i := range want {
		if uses[i] != want[i] {
			t.Fatalf("uses[%d] = %+v, want %+v (all %+v)", i, uses[i], want[i], uses)
		}
	}
	if uses, err := repo.ListAssetUses(ctx, logo, "", 10); err != nil || len(uses) != 3 {
		t.Fatalf("no url: the URL-only hero and a hero without an image do not match: %+v %v", uses, err)
	}
	if uses, err := repo.ListAssetUses(ctx, logo, "/media/uploads/logo.png", 2); err != nil || len(uses) != 2 {
		t.Fatalf("limit: %+v %v", uses, err)
	}
	if uses, err := repo.ListAssetUses(ctx, other, "", 10); err != nil || len(uses) != 2 || uses[0].Kind != media.UseStoreLogo || uses[1].Name != "Elsewhere "+tag {
		t.Fatalf("other: %+v %v", uses, err)
	}
	if uses, err := repo.ListAssetUses(ctx, id.New(), "", 10); err != nil || len(uses) != 0 {
		t.Fatalf("unused: %+v %v", uses, err)
	}
	if uses, err := repo.ListAssetUses(ctx, "", "", 10); err != nil || uses != nil {
		t.Fatalf("empty id: %+v %v", uses, err)
	}
	if uses, err := repo.ListAssetUses(ctx, logo, "", 0); err != nil || uses != nil {
		t.Fatalf("zero limit: %+v %v", uses, err)
	}
	if uses, err := repo.ListAssetUses(ctx, logo, "", -1); err != nil || uses != nil {
		t.Fatalf("negative limit: %+v %v", uses, err)
	}
}
