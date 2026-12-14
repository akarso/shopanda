package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	"github.com/akarso/shopanda/internal/domain/catalog"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1990: the product page shows every product image as a gallery.
func TestStorefrontProduct_GalleryShowsExtraImages(t *testing.T) {
	body := getDefaultProduct(t, defaultProductCase{
		product: &catalog.Product{
			ID: "mouse", Name: "Wireless Mouse", Slug: "wireless-mouse",
			Type: catalog.TypeSimple, Status: catalog.StatusActive,
			Attributes: map[string]any{
				"image_url": "/media/a1.jpg",
				"gallery_images": []any{
					map[string]any{"url": "/media/a2.jpg"},
					map[string]any{"url": "/media/a3.jpg"},
				},
			},
		},
		variants: []catalog.Variant{{ID: "v-mouse", ProductID: "mouse"}},
		pipe:     pricedStockPipeline(4999, "PLN", true),
	})
	for _, needle := range []string{
		`src="/media/a1.jpg"`,
		`class="pdp-gallery__thumbs"`,
		`data-src="/media/a2.jpg"`,
		`data-src="/media/a3.jpg"`,
		`/static/js/pdp-gallery.js`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("gallery missing %q\n%s", needle, body)
		}
	}
	if strings.Contains(body, "Gallery images") || strings.Contains(body, "gallery_images") {
		t.Fatal("gallery_images must not show as a specification row")
	}
}

type stubRenditions map[string]mediaApp.ImageRenditions

func (s stubRenditions) ImageRenditions(_ context.Context, ids []string) (map[string]mediaApp.ImageRenditions, error) {
	out := map[string]mediaApp.ImageRenditions{}
	for _, id := range ids {
		if r, ok := s[id]; ok {
			out[id] = r
		}
	}
	return out, nil
}

// PR-1990: thumbnails use the small size and the overlay the large size;
// an image without stored sizes uses its original URL for both.
func TestStorefrontProduct_GalleryUsesStoredSizes(t *testing.T) {
	product := &catalog.Product{
		ID: "mouse", Name: "Wireless Mouse", Slug: "wireless-mouse",
		Type: catalog.TypeSimple, Status: catalog.StatusActive,
		Attributes: map[string]any{
			"image_url":      "/media/a1.jpg",
			"image_asset_id": "a1",
			"gallery_images": []any{
				map[string]any{"asset_id": "a2", "url": "/media/a2.jpg"},
				map[string]any{"asset_id": "a1", "url": "/media/a1.jpg"}, // repeat of the main image
				map[string]any{"url": "/media/plain.jpg"},
				"not-an-object",
			},
		},
	}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) { return product, nil }}
	sizes := stubRenditions{
		"a1": {URL: "/media/a1.jpg", Sizes: []mediaApp.Rendition{{Name: "small", URL: "/media/a1-s.jpg", Width: 150}, {Name: "large", URL: "/media/a1-l.jpg", Width: 800}}},
		"a2": {URL: "/media/a2.jpg", Sizes: []mediaApp.Rendition{{Name: "small", URL: "/media/a2-s.jpg", Width: 150}}},
	}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithImageRenditions(sizes)
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/wireless-mouse", nil))
	body := rec.Body.String()
	for _, needle := range []string{
		`href="/media/a1-l.jpg" data-pdp-gallery-open`,
		`src="/media/a1.jpg" srcset="/media/a1-s.jpg 150w, /media/a1-l.jpg 800w, /media/a1.jpg 1600w" sizes="(max-width: 900px) 100vw, 660px" alt="Wireless Mouse" data-pdp-gallery-main`,
		`data-zoom-src="/media/a1-l.jpg" aria-current="true"><img src="/media/a1-s.jpg" alt="Wireless Mouse, Image 1 of 3"`,
		`href="/media/a2.jpg" data-pdp-gallery-thumb data-src="/media/a2.jpg"`,
		`data-zoom-src="/media/a2.jpg"><img src="/media/a2-s.jpg" alt="Wireless Mouse, Image 2 of 3"`,
		`data-src="/media/plain.jpg" data-srcset="" data-sizes="" data-zoom-src="/media/plain.jpg"><img src="/media/plain.jpg" alt="Wireless Mouse, Image 3 of 3"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("gallery missing %q\n%s", needle, body)
		}
	}
	if strings.Count(body, "data-pdp-gallery-thumb") != 3 {
		t.Fatalf("thumb count = %d, want 3", strings.Count(body, "data-pdp-gallery-thumb"))
	}
}

// PR-1990: one image looks as before (no thumbnail strip) but still opens
// the overlay.
func TestStorefrontProduct_SingleImageHasNoThumbnails(t *testing.T) {
	body := getDefaultProduct(t, defaultProductCase{
		product: &catalog.Product{
			ID: "mouse", Name: "Wireless Mouse", Slug: "wireless-mouse",
			Type: catalog.TypeSimple, Status: catalog.StatusActive,
			Attributes: map[string]any{"image_url": "/media/mouse.jpg"},
		},
		variants: []catalog.Variant{{ID: "v-mouse", ProductID: "mouse"}},
		pipe:     pricedStockPipeline(4999, "PLN", true),
	})
	if strings.Contains(body, "pdp-gallery__thumbs") {
		t.Fatal("a single image must not render a thumbnail strip")
	}
	if !strings.Contains(body, `href="/media/mouse.jpg" data-pdp-gallery-open`) || !strings.Contains(body, `/static/js/pdp-gallery.js`) {
		t.Fatalf("single image must still link to the overlay:\n%s", body)
	}
}

// PR-1990: a product with no image loads no gallery script.
func TestStorefrontProduct_NoImageNoGalleryScript(t *testing.T) {
	body := getDefaultProduct(t, defaultProductCase{
		product: &catalog.Product{
			ID: "mouse", Name: "Wireless Mouse", Slug: "wireless-mouse",
			Type: catalog.TypeSimple, Status: catalog.StatusActive,
		},
		variants: []catalog.Variant{{ID: "v-mouse", ProductID: "mouse"}},
		pipe:     pricedStockPipeline(4999, "PLN", true),
	})
	if strings.Contains(body, "pdp-gallery.js") || !strings.Contains(body, "product-detail-card__media--empty") {
		t.Fatal("no image: placeholder only, no gallery script")
	}
}
