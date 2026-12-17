package storefront_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type fakeInStockFilter struct {
	mode inventory.InStockFilterMode
	err  error
}

func (f fakeInStockFilter) InStockFilter(context.Context) (inventory.InStockFilterMode, error) {
	return f.mode, f.err
}

// PR-1983c: the shop setting hides the chip (and ignores in_stock), or
// starts listings filtered: the off link carries in_stock=0 across the
// listing and the on link drops the parameter. A read error shows the chip
// off.
func TestStorefrontHandler_InStockFilterModes(t *testing.T) {
	categories := []catalog.Category{{ID: "cat-mugs", Name: "Mugs", Slug: "mugs"}}
	categoryRepo := &mockStorefrontCategoryRepo{findAllFn: func(_ context.Context) ([]catalog.Category, error) {
		return categories, nil
	}}
	var last search.SearchQuery
	searchEngine := &mockSearchEngine{searchFn: func(_ context.Context, q search.SearchQuery) (search.SearchResult, error) {
		last = q
		return search.SearchResult{
			Products:      []search.Product{{Name: "Tall Mug", Slug: "tall-mug"}},
			Total:         5,
			Facets:        map[string][]search.FacetValue{"category": {{Value: "Mugs", Count: 3}}},
			HasPriceRange: true, PriceMin: 1000, PriceMax: 5000,
		}, nil
	}}
	render := func(reader fakeInStockFilter, path string) (string, bool) {
		t.Helper()
		h := storefront.NewStorefrontHandler(loadDefaultTheme(t), &mockStorefrontRepo{}, categoryRepo,
			composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine).
			WithInStockFilter(reader)
		rec := httptest.NewRecorder()
		newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", path, rec.Code)
		}
		return rec.Body.String(), last.Filters[search.FilterInStock] == true
	}
	check := func(name, body, want string, present bool) {
		t.Helper()
		if strings.Contains(body, want) != present {
			t.Errorf("%s: contains %s = %v, want %v", name, want, !present, present)
		}
	}

	hide := fakeInStockFilter{mode: inventory.InStockFilterHide}
	for _, path := range []string{"/products", "/products?in_stock=1", "/categories/mugs?in_stock=1"} {
		body, filtered := render(hide, path)
		if filtered {
			t.Errorf("hide %s: filtered", path)
		}
		check("hide "+path, body, "In stock only", false)
		check("hide "+path, body, "in_stock=", false)
	}

	on := fakeInStockFilter{mode: inventory.InStockFilterOn}
	body, filtered := render(on, "/products?sort=name_asc&page=2")
	if !filtered {
		t.Fatal("on, no param: not filtered")
	}
	check("on", body, `<a class="chip chip--active" href="/products?in_stock=0&amp;page=1&amp;per_page=12&amp;sort=name_asc&amp;view=grid" aria-current="true">In stock only <strong>5</strong></a>`, true)
	check("on", body, `href="/categories/mugs?sort=name_asc"`, true)
	check("on", body, `name="in_stock"`, false)
	for _, path := range []string{"/products?in_stock=0&sort=name_asc&page=2", "/products?in_stock=no&sort=name_asc&page=2"} {
		body, filtered = render(on, path)
		if filtered {
			t.Fatalf("on, %s: filtered", path)
		}
		check("on off "+path, body, `<a class="chip" href="/products?page=1&amp;per_page=12&amp;sort=name_asc&amp;view=grid">In stock only</a>`, true)
		check("on off "+path, body, `href="/categories/mugs?in_stock=0&amp;sort=name_asc"`, true)
		check("on off "+path, body, `<input type="hidden" name="in_stock" value="0">`, true)
	}
	for _, path := range []string{"/products?in_stock=1", "/products?in_stock=%20"} {
		if _, filtered = render(on, path); !filtered {
			t.Fatalf("on, %s: not filtered", path)
		}
	}

	for name, reader := range map[string]fakeInStockFilter{
		"show":  {mode: inventory.InStockFilterShow},
		"error": {mode: inventory.InStockFilterOn, err: errors.New("db down")},
	} {
		body, filtered = render(reader, "/products?sort=name_asc")
		if filtered {
			t.Errorf("%s: filtered", name)
		}
		check(name, body, `<a class="chip" href="/products?in_stock=1&amp;page=1&amp;per_page=12&amp;sort=name_asc&amp;view=grid">In stock only</a>`, true)
	}
}
