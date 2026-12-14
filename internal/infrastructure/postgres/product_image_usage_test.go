package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-2124: media delete refuses an asset still shown as a product's featured
// image or gallery image (by asset id, or by URL when no id was stored).
func TestProductRepo_ListUsingImage(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()
	assetID := id.New()
	url := "https://shop.example/media/uploads/" + assetID + "/mug.png"
	suffix := assetID[:8]
	create := func(name string, attrs map[string]interface{}, status catalog.Status) {
		t.Helper()
		p := mustNewProduct(t, name, name+"-"+suffix)
		p.Attributes = attrs
		p.Status = status
		if err := repo.Create(ctx, &p); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
	}
	create("featured", map[string]interface{}{catalog.AttrImageURL: url, catalog.AttrImageAssetID: assetID}, catalog.StatusActive)
	create("typed", map[string]interface{}{catalog.AttrImageURL: url}, catalog.StatusDraft)
	create("gallery", map[string]interface{}{catalog.AttrGalleryImages: catalog.GalleryAttrValue([]catalog.GalleryImage{{AssetID: "other", URL: "https://x/a.png"}, {AssetID: assetID, URL: url}})}, catalog.StatusArchived)
	create("gallery-url", map[string]interface{}{catalog.AttrGalleryImages: catalog.GalleryAttrValue([]catalog.GalleryImage{{URL: url}})}, catalog.StatusDraft)
	create("unrelated", map[string]interface{}{catalog.AttrImageURL: "https://x/b.png", catalog.AttrGalleryImages: "not-a-list"}, catalog.StatusActive)

	got, err := repo.ListUsingImage(ctx, assetID, url, 10)
	if err != nil {
		t.Fatalf("ListUsingImage: %v", err)
	}
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	want := "featured gallery gallery-url typed"
	if s := joinSpace(names); s != want {
		t.Fatalf("products = %q, want %q", s, want)
	}
	if got, _ := repo.ListUsingImage(ctx, assetID, url, 2); len(got) != 2 {
		t.Fatalf("limit 2 returned %d", len(got))
	}
	if got, err := repo.ListUsingImage(ctx, id.New(), "", 10); err != nil || len(got) != 0 {
		t.Fatalf("unused asset = %v, %v", got, err)
	}
}

func joinSpace(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += " "
		}
		out += v
	}
	return out
}
