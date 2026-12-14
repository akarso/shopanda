package storefront

import (
	"context"
	"testing"

	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
)

func testRenditions(width int) *mediaApp.ImageRenditions {
	return &mediaApp.ImageRenditions{URL: "/m/a.jpg", Width: width, Sizes: []mediaApp.Rendition{
		{Name: "small", URL: "/m/s/a.jpg", Width: 150},
		{Name: "medium", URL: "/m/m/a.jpg", Width: 400},
		{Name: "large", URL: "/m/l/a.jpg", Width: 800},
		{Name: "old_preset", URL: "/m/o/a.jpg", Width: 0},
	}}
}

// PR-1991: the size choice stored with an attached image.
func TestPickImageSource_Choices(t *testing.T) {
	a := imageAttachment{url: "/m/a.jpg", assetID: "a"}
	cases := []struct {
		name, size string
		r          *mediaApp.ImageRenditions
		want       imageSource
	}{
		{"auto, known width", "", testRenditions(2000), imageSource{Src: "/m/a.jpg", SrcSet: "/m/s/a.jpg 150w, /m/m/a.jpg 400w, /m/l/a.jpg 800w, /m/a.jpg 2000w", Sizes: "S"}},
		{"auto keyword", "auto", testRenditions(2000), imageSource{Src: "/m/a.jpg", SrcSet: "/m/s/a.jpg 150w, /m/m/a.jpg 400w, /m/l/a.jpg 800w, /m/a.jpg 2000w", Sizes: "S"}},
		{"auto, unknown width", "", testRenditions(0), imageSource{Src: "/m/a.jpg", SrcSet: "/m/s/a.jpg 150w, /m/m/a.jpg 400w, /m/l/a.jpg 800w, /m/a.jpg 1600w", Sizes: "S"}},
		{"auto, small original drops enlarged and equal sizes", "", &mediaApp.ImageRenditions{URL: "/m/a.jpg", Width: 400, Sizes: []mediaApp.Rendition{
			{Name: "small", URL: "/m/s/a.jpg", Width: 150}, {Name: "medium", URL: "/m/m/a.jpg", Width: 400}, {Name: "large", URL: "/m/l/a.jpg", Width: 400},
		}}, imageSource{Src: "/m/a.jpg", SrcSet: "/m/s/a.jpg 150w, /m/m/a.jpg 400w", Sizes: "S"}},
		{"full", "full", testRenditions(2000), imageSource{Src: "/m/a.jpg"}},
		{"named size", "Medium", testRenditions(2000), imageSource{Src: "/m/m/a.jpg"}},
		{"missing named size falls back to auto", "huge", testRenditions(2000), imageSource{Src: "/m/a.jpg", SrcSet: "/m/s/a.jpg 150w, /m/m/a.jpg 400w, /m/l/a.jpg 800w, /m/a.jpg 2000w", Sizes: "S"}},
		{"no stored sizes", "", nil, imageSource{Src: "/m/a.jpg"}},
		{"only the original", "", &mediaApp.ImageRenditions{URL: "/m/a.jpg", Width: 900}, imageSource{Src: "/m/a.jpg"}},
	}
	for _, tc := range cases {
		a.size = tc.size
		if got := pickImageSource(a, tc.r, "S"); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestImageSrcSet_EscapesSeparators(t *testing.T) {
	r := &mediaApp.ImageRenditions{Width: 1000, Sizes: []mediaApp.Rendition{{Name: "small", URL: "/m/s/a b,c.jpg", Width: 150}}}
	if got := imageSrcSet("/m/a b,c.jpg", r); got != "/m/s/a%20b%2Cc.jpg 150w, /m/a%20b%2Cc.jpg 1000w" {
		t.Fatalf("srcset = %q", got)
	}
}

type fakeRenditionLookup struct {
	calls int
	data  map[string]mediaApp.ImageRenditions
}

func (f *fakeRenditionLookup) ImageRenditions(_ context.Context, ids []string) (map[string]mediaApp.ImageRenditions, error) {
	f.calls++
	out := map[string]mediaApp.ImageRenditions{}
	for _, id := range ids {
		if r, ok := f.data[id]; ok {
			out[id] = r
		}
	}
	return out, nil
}

// PR-1991: home category tiles and content blocks read sizes in one call.
func TestStorefrontImages_TilesAndBlocks(t *testing.T) {
	lookup := &fakeRenditionLookup{data: map[string]mediaApp.ImageRenditions{"a": *testRenditions(2000)}}
	h := &StorefrontHandler{imageRenditions: lookup}

	tiles := storefrontCategoryTree(nil)
	tiles = append(tiles, StorefrontCategoryNavItem{Label: "Audio", ImageURL: "/m/a.jpg", image: imageAttachment{url: "/m/a.jpg", assetID: "a"},
		Children: []StorefrontCategoryNavItem{{Label: "Speakers", ImageURL: "/m/a.jpg", image: imageAttachment{url: "/m/a.jpg", assetID: "a", size: "small"}}}})
	h.withCategoryTileImages(context.Background(), tiles)
	if tiles[0].ImageSrcSet == "" || tiles[0].ImageSizes != sizesCategoryTile {
		t.Fatalf("tile = %+v", tiles[0])
	}
	if child := tiles[0].Children[0]; child.ImageURL != "/m/s/a.jpg" || child.ImageSrcSet != "" {
		t.Fatalf("child tile = %+v", child)
	}

	blocks, _ := storefrontBlocksFromResolved([]cmsApp.ResolvedContentBlock{
		{ID: "b1", Type: "hero", Data: map[string]interface{}{"headline": "Hi", "image_url": "/m/a.jpg", "image_asset_id": "a", "image_size": "large"}},
		{ID: "b2", Type: "product_carousel", Data: map[string]interface{}{"products": []map[string]interface{}{
			{"id": "p1", "name": "Widget", "slug": "widget", "image_url": "/m/a.jpg", "image_asset_id": "a"},
		}}},
	})
	h.withBlockImages(context.Background(), blocks)
	if blocks[0].ImageURL != "/m/l/a.jpg" || blocks[0].ImageSrcSet != "" {
		t.Fatalf("hero = %+v", blocks[0])
	}
	if card := blocks[1].Products[0]; card.ImageSrcSet == "" || card.ImageSizes != sizesProductCard {
		t.Fatalf("carousel card = %+v", card)
	}
	if lookup.calls != 2 {
		t.Fatalf("lookup calls = %d, want one per call site", lookup.calls)
	}
}
