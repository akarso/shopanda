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

// PR-1983b: the Availability chip turns the in_stock filter on (page 1,
// other filters kept, no count) and off (with the result count); the other
// listing links and the price form keep it; an empty listing has no chip
// unless the filter emptied it.
func TestStorefrontHandler_InStockFilter(t *testing.T) {
	categories := []catalog.Category{{ID: "cat-mugs", Name: "Mugs", Slug: "mugs"}}
	categoryRepo := &mockStorefrontCategoryRepo{findAllFn: func(_ context.Context) ([]catalog.Category, error) {
		return categories, nil
	}}
	var queries []search.SearchQuery
	total := 7
	searchEngine := &mockSearchEngine{searchFn: func(_ context.Context, q search.SearchQuery) (search.SearchResult, error) {
		queries = append(queries, q)
		if total == 0 {
			return search.SearchResult{}, nil
		}
		return search.SearchResult{
			Products:      []search.Product{{Name: "Tall Mug", Slug: "tall-mug"}},
			Total:         total,
			Facets:        map[string][]search.FacetValue{"category": {{Value: "Mugs", Count: 3}}},
			HasPriceRange: true, PriceMin: 1000, PriceMax: 5000,
		}, nil
	}}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), &mockStorefrontRepo{}, categoryRepo,
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine)
	get := func(path string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	has := func(body, want string) {
		t.Helper()
		if !strings.Contains(body, want) {
			t.Errorf("body missing %s", want)
		}
	}

	body := get("/products?sort=name_asc&page=2")
	if _, ok := queries[0].Filters[search.FilterInStock]; ok {
		t.Fatalf("filter set without in_stock: %v", queries[0].Filters)
	}
	has(body, `<span class="eyebrow">Availability</span>`)
	has(body, `<a class="chip" href="/products?in_stock=1&amp;page=1&amp;per_page=12&amp;sort=name_asc&amp;view=grid">In stock only</a>`)

	for _, path := range []string{"/products?in_stock=1&sort=name_asc&page=2", "/products?in_stock=true&sort=name_asc&page=2"} {
		queries = nil
		body = get(path)
		if queries[0].Filters[search.FilterInStock] != true {
			t.Fatalf("%s: filters = %v", path, queries[0].Filters)
		}
		has(body, `<a class="chip chip--active" href="/products?page=1&amp;per_page=12&amp;sort=name_asc&amp;view=grid" aria-current="true">In stock only <strong>7</strong></a>`)
		has(body, `href="/categories/mugs?in_stock=1&amp;sort=name_asc"`)
		has(body, `<input type="hidden" name="in_stock" value="1">`)
		has(body, `href="/products?in_stock=1&amp;page=1&amp;per_page=12&amp;sort=name_asc&amp;view=list"`)
	}
	queries = nil
	if body = get("/products?in_stock=0"); queries[0].Filters[search.FilterInStock] != nil || strings.Contains(body, `aria-current="true">In stock only`) {
		t.Fatalf("in_stock=0: filters %v", queries[0].Filters)
	}

	total = 0
	if body = get("/products"); strings.Contains(body, "In stock only") {
		t.Error("empty listing shows the chip")
	}
	has(get("/products?in_stock=1"), `aria-current="true">In stock only</a>`)
}
