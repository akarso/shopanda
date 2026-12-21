package postgres_test

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1962c2: ordered documents, titles kept, unknown ids refused, product
// delete cascades, a listed file cannot be deleted and media names it.
func TestProductDocumentRepo(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	if _, err := postgres.NewProductDocumentRepo(nil); err == nil {
		t.Fatal("nil db: want error")
	}
	repo, err := postgres.NewProductDocumentRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	products, _ := postgres.NewProductRepo(db)
	assets, _ := postgres.NewAssetRepo(db)
	usage, _ := postgres.NewMediaUsageRepo(db)
	ctx := productRepoAdminCtx()
	tag := id.New()[:8]
	mkProduct := func(name string) catalog.Product {
		p := mustNewProduct(t, name+" "+tag, name+"-"+tag)
		if err := products.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mkAsset := func(name string) string {
		a, err := media.NewAsset(id.New(), "uploads/"+tag+"/"+name, name, "application/pdf", 10)
		if err != nil {
			t.Fatal(err)
		}
		if err := assets.Save(ctx, &a); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			db.Exec(`DELETE FROM product_documents WHERE asset_id = $1`, a.ID)
			db.Exec(`DELETE FROM assets WHERE id = $1`, a.ID)
		})
		return a.ID
	}
	main, other := mkProduct("Main"), mkProduct("Other")
	d1, d2 := mkAsset("manual.pdf"), mkAsset("sheet.pdf")

	if got, err := repo.ListDocuments(ctx, main.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty = %#v, %v", got, err)
	}
	err = repo.ReplaceDocuments(ctx, main.ID, []catalog.ProductDocument{
		{AssetID: d2, Title: "Sheet"},
		{AssetID: d1, Titles: map[string]string{"pl": "Instrukcja", "pt-BR": "Manual"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.ListDocuments(ctx, main.ID)
	if err != nil || len(got) != 2 || got[0].AssetID != d2 || got[0].Title != "Sheet" || len(got[0].Titles) != 0 ||
		got[1].AssetID != d1 || got[1].Title != "" || got[1].Titles["pl"] != "Instrukcja" || got[1].Titles["pt-BR"] != "Manual" {
		t.Fatalf("list = %+v, %v", got, err)
	}
	var stored string
	if err := db.QueryRow(`SELECT titles::text FROM product_documents WHERE asset_id = $1`, d2).Scan(&stored); err != nil || stored != "{}" {
		t.Fatalf("titles without languages = %q, %v; want {}", stored, err)
	}
	// The stored order is kept in both directions (not the id order).
	if err := repo.ReplaceDocuments(ctx, main.ID, []catalog.ProductDocument{{AssetID: d1}, {AssetID: d2}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.ListDocuments(ctx, main.ID); len(got) != 2 || got[0].AssetID != d1 || got[1].AssetID != d2 {
		t.Fatalf("reversed = %+v", got)
	}
	// Replace reorders and drops.
	if err := repo.ReplaceDocuments(ctx, main.ID, []catalog.ProductDocument{{AssetID: d1}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.ListDocuments(ctx, main.ID); len(got) != 1 || got[0].AssetID != d1 {
		t.Fatalf("after replace = %+v", got)
	}
	if err := repo.ReplaceDocuments(ctx, other.ID, []catalog.ProductDocument{{AssetID: d1}}); err != nil {
		t.Fatal(err)
	}

	// Refused writes change nothing.
	for name, c := range map[string]struct {
		product string
		docs    []catalog.ProductDocument
		code    apperror.Code
		want    string
	}{
		"unknown file":    {main.ID, []catalog.ProductDocument{{AssetID: d2}, {AssetID: "missing"}}, apperror.CodeNotFound, "media file not found"},
		"unknown product": {id.New(), []catalog.ProductDocument{{AssetID: d1}}, apperror.CodeNotFound, "product not found"},
		"twice":           {main.ID, []catalog.ProductDocument{{AssetID: d2}, {AssetID: d2}}, apperror.CodeValidation, "listed twice"},
		"bad product id":  {"not-a-uuid", nil, apperror.CodeValidation, "invalid product id"},
	} {
		err := repo.ReplaceDocuments(ctx, c.product, c.docs)
		if !apperror.Is(err, c.code) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if got, _ := repo.ListDocuments(ctx, main.ID); len(got) != 1 || got[0].AssetID != d1 {
		t.Fatalf("after refused = %+v", got)
	}

	// Media names the products, and the row delete is refused.
	uses, err := usage.ListAssetUses(ctx, d1, "", 10)
	if err != nil || len(uses) != 2 || uses[0].Kind != media.UseProductDocument ||
		uses[0].Name != "Main "+tag+" (Main-"+tag+")" || uses[1].Name != "Other "+tag+" (Other-"+tag+")" {
		t.Fatalf("uses = %+v, %v", uses, err)
	}
	if uses, _ := usage.ListAssetUses(ctx, d2, "", 10); len(uses) != 0 {
		t.Fatalf("unlisted file uses = %+v", uses)
	}
	if err := assets.Delete(ctx, d1); !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "listed as a product document") {
		t.Fatalf("delete listed asset: %v", err)
	}

	// Deleting a product drops its list.
	if _, err := db.Exec(`DELETE FROM products WHERE id = $1`, other.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.ListDocuments(ctx, other.ID); len(got) != 0 {
		t.Fatalf("after product delete = %+v", got)
	}
	if err := repo.ReplaceDocuments(ctx, main.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := assets.Delete(ctx, d1); err != nil {
		t.Fatalf("delete unlisted asset: %v", err)
	}
}
