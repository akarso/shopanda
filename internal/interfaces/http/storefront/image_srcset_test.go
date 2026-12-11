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
	"github.com/akarso/shopanda/internal/domain/search"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func srcsetSizes() stubRenditions {
	return stubRenditions{
		"a1": {URL: "/media/a1.jpg", Width: 1600, Height: 2000, Sizes: []mediaApp.Rendition{
			{Name: "small", URL: "/media/a1-s.jpg", Width: 150},
			{Name: "medium", URL: "/media/a1-m.jpg", Width: 320},
			{Name: "large", URL: "/media/a1-l.jpg", Width: 640},
		}},
	}
}

func listingWithProduct(t *testing.T, attrs map[string]any) string {
	t.Helper()
	product := &catalog.Product{ID: "p1", Name: "Widget", Slug: "widget", Status: catalog.StatusActive, Attributes: attrs}
	plp := composition.NewPipeline[composition.ListingContext]()
	plp.AddStep(addListingBlockStep{name: "listing", typ: "product_grid"})
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	engine := &mockSearchEngine{searchFn: func(context.Context, search.SearchQuery) (search.SearchResult, error) {
		return search.SearchResult{Products: []search.Product{{ID: "p1", Name: "Widget", Slug: "widget", Attributes: attrs}}, Total: 1}, nil
	}}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), plp, engine).
		WithImageRenditions(srcsetSizes())
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	return rec.Body.String()
}

// PR-1991: a product card offers the stored sizes through srcset.
func TestStorefrontImages_ProductCardSrcset(t *testing.T) {
	body := listingWithProduct(t, map[string]any{"image_url": "/media/a1.jpg", "image_asset_id": "a1"})
	want := `src="/media/a1.jpg" srcset="/media/a1-s.jpg 150w, /media/a1-m.jpg 320w, /media/a1-l.jpg 640w, /media/a1.jpg 1600w" sizes="`
	if !strings.Contains(body, want) {
		t.Fatalf("card missing %q\n%s", want, body)
	}
}
