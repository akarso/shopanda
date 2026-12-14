package exporter_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type mapImageResolver map[string]string

func (m mapImageResolver) ResolveImageURL(_ context.Context, url string) (string, error) {
	if id, ok := m[url]; ok {
		return id, nil
	}
	return "", errors.New("not in library")
}

// PR-2131: product CSV carries image_url and gallery_images ("|"-separated),
// and export → import keeps them with their asset ids.
func TestProductCSV_ImagesRoundTrip(t *testing.T) {
	const base = "https://cdn.example/media/uploads/"
	attrs := map[string]interface{}{
		catalog.AttrImageURL:     base + "a1/front.png",
		catalog.AttrImageAssetID: "a1",
		catalog.AttrGalleryImages: catalog.GalleryAttrValue([]catalog.GalleryImage{
			{AssetID: "a2", URL: base + "a2/side.png"}, {AssetID: "a3", URL: base + "a3/back.png"},
		}),
	}
	src := &mockProductRepo{products: []catalog.Product{
		{ID: "mug", Name: "Mug", Slug: "mug", Type: catalog.TypeSimple, Status: catalog.StatusDraft, Attributes: attrs, VisibilityModes: catalog.DefaultVisibilityAxes()},
		{ID: "box", Name: "Box", Slug: "box", Type: catalog.TypeSimple, Status: catalog.StatusDraft, VisibilityModes: catalog.DefaultVisibilityAxes()},
	}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"mug": {{ID: "v1", ProductID: "mug", SKU: "MUG-S"}, {ID: "v2", ProductID: "mug", SKU: "MUG-L"}},
		"box": {{ID: "v3", ProductID: "box", SKU: "BOX-1"}},
	}}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	records := parseCSV(t, bytes.NewBuffer(buf.Bytes()))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	gallery := base + "a2/side.png|" + base + "a3/back.png"
	for _, r := range records[1:] {
		want := [2]string{base + "a1/front.png", gallery}
		if r[col["sku"]] == "BOX-1" {
			want = [2]string{}
		}
		if got := [2]string{r[col["image_url"]], r[col["gallery_images"]]}; got != want {
			t.Fatalf("%s cells = %v, want %v", r[col["sku"]], got, want)
		}
	}

	dst := &roundTripProductRepo{}
	resolver := mapImageResolver{base + "a1/front.png": "a1", base + "a2/side.png": "a2", base + "a3/back.png": "a3"}
	res, err := importer.NewProductImporter(dst, &recordingVariantRepo{}, nil).WithImageResolver(resolver).
		Import(context.Background(), bytes.NewReader(buf.Bytes()))
	if err != nil || len(res.Errors) != 0 || res.Products != 2 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	for _, p := range dst.products {
		if p.Slug != "mug" {
			continue
		}
		if p.Attributes[catalog.AttrImageAssetID] != "a1" || catalog.ProductImageURL(p.Attributes) != base+"a1/front.png" {
			t.Fatalf("featured = %v", p.Attributes)
		}
		if got, want := fmt.Sprint(catalog.ProductGalleryImages(p.Attributes)), fmt.Sprint(catalog.ProductGalleryImages(attrs)); got != want {
			t.Fatalf("gallery = %s, want %s", got, want)
		}
	}
}
