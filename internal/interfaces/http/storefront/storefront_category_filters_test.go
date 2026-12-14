package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1976: choosing a category in a filtered listing keeps the active
// layered filters (attributes, price, sort, view) and resets the page.
func TestStorefrontHandler_CategoryLinksKeepActiveFilters(t *testing.T) {
	parentID := "cat-root"
	categories := []catalog.Category{
		{ID: "cat-root", Name: "Electronics", Slug: "electronics"},
		{ID: "cat-child", ParentID: &parentID, Name: "Headphones", Slug: "headphones"},
		{ID: "cat-sibling", ParentID: &parentID, Name: "Speakers", Slug: "speakers"},
	}
	categoryRepo := &mockStorefrontCategoryRepo{findAllFn: func(_ context.Context) ([]catalog.Category, error) {
		return categories, nil
	}}
	searchEngine := &mockSearchEngine{searchFn: func(_ context.Context, _ search.SearchQuery) (search.SearchResult, error) {
		return search.SearchResult{
			Products: []search.Product{{Name: "Studio Headset", Slug: "studio-headset"}},
			Total:    1,
			Facets: map[string][]search.FacetValue{
				"category": {
					{Value: "Headphones", Count: 1},
					{Value: "Speakers", Count: 2},
				},
			},
		}, nil
	}}
	h := storefront.NewStorefrontHandler(createTestTheme(t), &mockStorefrontRepo{}, categoryRepo,
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine)

	const filters = "attr_color=red&amp;price_min=10&amp;sort=name_asc&amp;view=list"
	tests := []struct {
		name string
		path string
		want []string
	}{
		{
			name: "category facet on category page",
			path: "/categories/headphones?attr_color=red&price_min=10&sort=name_asc&view=list&page=2",
			want: []string{
				`href="/categories/speakers?` + filters + `"`,
				`href="/categories/headphones?` + filters + `" data-selected="true"`,
			},
		},
		{
			name: "sub-category chip",
			path: "/categories/electronics?attr_color=red&price_min=10&sort=name_asc&view=list&page=2",
			want: []string{`href="/categories/headphones?` + filters + `"`},
		},
		{
			name: "categories index",
			path: "/categories?attr_color=red&price_min=10&sort=name_asc&view=list&page=2",
			want: []string{
				`href="/categories/electronics?` + filters + `"`,
				`href="/categories/speakers?` + filters + `"`,
			},
		},
		{
			name: "category facet on products",
			path: "/products?attr_color=red&price_min=10&sort=name_asc&view=list&page=2",
			want: []string{`href="/categories/speakers?` + filters + `"`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
			}
			body := rec.Body.String()
			for _, want := range tc.want {
				if !strings.Contains(body, want) {
					t.Errorf("body missing %s\nbody: %s", want, body)
				}
			}
		})
	}
}

// A category link without active filters stays a bare path.
func TestStorefrontHandler_CategoryLinksWithoutFiltersStayBare(t *testing.T) {
	parentID := "cat-root"
	categoryRepo := &mockStorefrontCategoryRepo{findAllFn: func(_ context.Context) ([]catalog.Category, error) {
		return []catalog.Category{
			{ID: "cat-root", Name: "Electronics", Slug: "electronics"},
			{ID: "cat-child", ParentID: &parentID, Name: "Headphones", Slug: "headphones"},
		}, nil
	}}
	searchEngine := &mockSearchEngine{searchFn: func(_ context.Context, _ search.SearchQuery) (search.SearchResult, error) {
		return search.SearchResult{Facets: map[string][]search.FacetValue{}}, nil
	}}
	h := storefront.NewStorefrontHandler(createTestTheme(t), &mockStorefrontRepo{}, categoryRepo,
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine)

	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/categories/electronics?page=3", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, `href="/categories/headphones"`) {
		t.Fatalf("body missing bare sub-category link: %s", body)
	}
}
