package importer_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

const imgBase = "https://cdn.example/media/uploads/"

type fakeImageResolver map[string]string

func (f fakeImageResolver) ResolveImageURL(_ context.Context, url string) (string, error) {
	if id, ok := f[strings.TrimSpace(url)]; ok {
		return id, nil
	}
	return "", errors.New("image URL is not a public image in the media library")
}

func libraryImages(n int) fakeImageResolver {
	f := fakeImageResolver{}
	for i := 1; i <= n; i++ {
		f[fmt.Sprintf("%sa%d/img.png", imgBase, i)] = fmt.Sprintf("a%d", i)
	}
	return f
}

func imgURL(i int) string { return fmt.Sprintf("%sa%d/img.png", imgBase, i) }

func importImagesCSV(t *testing.T, csv string, existing *catalog.Product, resolver importer.ImageResolver) (*importer.Result, *mockProductRepo, *mockVariantRepo) {
	t.Helper()
	prodRepo := &mockProductRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		if existing != nil && slug == existing.Slug {
			return existing, nil
		}
		return nil, nil
	}}
	varRepo := &mockVariantRepo{}
	imp := importer.NewProductImporter(prodRepo, varRepo, nil)
	if resolver != nil {
		imp = imp.WithImageResolver(resolver)
	}
	result, err := imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result, prodRepo, varRepo
}

// PR-2131: image_url and gallery_images set the featured image and gallery
// on create, matched to media library assets; they are not attributes.
func TestImport_ImageColumnsOnCreate(t *testing.T) {
	gallery := imgURL(2) + " | " + imgURL(3)
	csv := "name,slug,sku,image_url,gallery_images\n" +
		"Mug,mug,MUG-S," + imgURL(1) + ",\"" + gallery + "\"\n" +
		"Mug,mug,MUG-L," + imgURL(1) + "," + imgURL(2) + "|" + imgURL(3) + "\n" +
		"Plain,plain,PLAIN-1,,\n"
	result, prodRepo, varRepo := importImagesCSV(t, csv, nil, libraryImages(3))
	if len(result.Errors) > 0 || result.Products != 2 || result.Variants != 3 {
		t.Fatalf("result = %+v", result)
	}
	bySlug := map[string]*catalog.Product{}
	for _, p := range prodRepo.products {
		bySlug[p.Slug] = p
	}
	mug := bySlug["mug"].Attributes
	if mug[catalog.AttrImageURL] != imgURL(1) || mug[catalog.AttrImageAssetID] != "a1" {
		t.Fatalf("featured = %v / %v", mug[catalog.AttrImageURL], mug[catalog.AttrImageAssetID])
	}
	got := catalog.ProductGalleryImages(mug)
	want := []catalog.GalleryImage{{AssetID: "a2", URL: imgURL(2)}, {AssetID: "a3", URL: imgURL(3)}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("gallery = %v, want %v", got, want)
	}
	if len(bySlug["plain"].Attributes) != 0 {
		t.Fatalf("plain attributes = %v", bySlug["plain"].Attributes)
	}
	for _, v := range varRepo.variants {
		if _, ok := v.Attributes["image_url"]; ok {
			t.Fatalf("image_url stored as variant attribute on %s", v.SKU)
		}
		if _, ok := v.Attributes["gallery_images"]; ok {
			t.Fatalf("gallery_images stored as variant attribute on %s", v.SKU)
		}
	}
}

func TestImport_ImageColumnErrors(t *testing.T) {
	tooMany := make([]string, catalog.MaxGalleryImages+1)
	for i := range tooMany {
		tooMany[i] = imgURL(i + 1)
	}
	for name, tc := range map[string]struct {
		row, want string
		resolver  importer.ImageResolver
	}{
		"unknown featured": {"Mug,mug,MUG-1,https://elsewhere.example/a.png,", `image_url "https://elsewhere.example/a.png": image URL is not a public image`, libraryImages(3)},
		"unknown gallery":  {"Mug,mug,MUG-1,," + imgURL(9), "gallery_images \"" + imgURL(9) + "\": image URL is not", libraryImages(3)},
		"too many":         {"Mug,mug,MUG-1,," + strings.Join(tooMany, "|"), "gallery_images has 20 images (at most 19)", libraryImages(25)},
		"repeated":         {"Mug,mug,MUG-1,," + imgURL(1) + "|" + imgURL(1), "gallery_images repeats " + imgURL(1), libraryImages(3)},
		"no media library": {"Mug,mug,MUG-1," + imgURL(1) + ",", "image_url and gallery_images need the media library", nil},
	} {
		t.Run(name, func(t *testing.T) {
			result, prodRepo, _ := importImagesCSV(t, "name,slug,sku,image_url,gallery_images\n"+tc.row+"\n", nil, tc.resolver)
			if !hasError(result, tc.want) || len(prodRepo.products) != 0 {
				t.Fatalf("errors = %v (products %d), want %q", result.Errors, len(prodRepo.products), tc.want)
			}
		})
	}
}

func TestImport_ImageColumnsConflictAcrossRows(t *testing.T) {
	csv := "name,slug,sku,image_url\n" +
		"Mug,mug,MUG-S," + imgURL(1) + "\n" +
		"Mug,mug,MUG-L," + imgURL(2) + "\n"
	result, prodRepo, _ := importImagesCSV(t, csv, nil, libraryImages(3))
	if !hasError(result, `conflicting image_url values for slug "mug"`) || len(prodRepo.products) != 0 {
		t.Fatalf("errors = %v", result.Errors)
	}
}

// Import does not update images of existing products: the same values (as
// written by export) add the variant, other values skip the slug.
func TestImport_ImageColumnsExistingProduct(t *testing.T) {
	existing := &catalog.Product{ID: "p1", Name: "Mug", Slug: "mug", Type: catalog.TypeSimple, Status: catalog.StatusDraft,
		Attributes: map[string]interface{}{
			catalog.AttrImageURL:      imgURL(1),
			catalog.AttrGalleryImages: catalog.GalleryAttrValue([]catalog.GalleryImage{{AssetID: "a2", URL: imgURL(2)}}),
		}}
	header := "name,slug,sku,image_url,gallery_images\n"

	result, _, varRepo := importImagesCSV(t, header+"Mug,mug,MUG-XL,"+imgURL(1)+","+imgURL(2)+"\n", existing, nil)
	if len(result.Errors) > 0 || len(varRepo.variants) != 1 {
		t.Fatalf("same images: result = %+v", result)
	}

	result, _, varRepo = importImagesCSV(t, header+"Mug,mug,MUG-XL,"+imgURL(3)+","+imgURL(2)+"\n", existing, libraryImages(3))
	if !hasError(result, "image_url updates via CSV are not supported") || len(varRepo.variants) != 0 {
		t.Fatalf("other featured: errors = %v", result.Errors)
	}
	result, _, varRepo = importImagesCSV(t, header+"Mug,mug,MUG-XL,,"+imgURL(2)+"|"+imgURL(3)+"\n", existing, libraryImages(3))
	if !hasError(result, "gallery_images updates via CSV are not supported") || len(varRepo.variants) != 0 {
		t.Fatalf("other gallery: errors = %v", result.Errors)
	}
}
