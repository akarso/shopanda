package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type fpcInStockMode inventory.InStockFilterMode

func (m fpcInStockMode) InStockFilter(context.Context) (inventory.InStockFilterMode, error) {
	return inventory.InStockFilterMode(m), nil
}

// fpcInStockRouter is a storefront with the full-page cache on whose search
// engine records whether each query asked for in-stock products only.
func fpcInStockRouter(t *testing.T, mode inventory.InStockFilterMode) (http.Handler, *[]bool) {
	t.Helper()
	var asked []bool
	engine := &mockSearchEngine{searchFn: func(_ context.Context, q search.SearchQuery) (search.SearchResult, error) {
		asked = append(asked, search.FilterBoolTrue(q.Filters[search.FilterInStock]))
		return search.SearchResult{Products: []search.Product{}, Facets: map[string][]search.FacetValue{}}, nil
	}}
	h := storefront.NewStorefrontHandler(createTestTheme(t), &fpcProductRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		engine,
	).WithFullPageCache(newFPCMemCache(), time.Minute, true, nil).WithInStockFilter(fpcInStockMode(mode))
	return newStorefrontRouter(h), &asked
}

func fpcGet(router http.Handler, target string) string {
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec.Header().Get("X-Shopanda-Cache")
}

// PR-2141: the cache kept in_stock out of the request, so "In stock only"
// did nothing with the full-page cache on (found live in PR-2140).
func TestFullPageCache_InStockFilterReachesSearch(t *testing.T) {
	router, asked := fpcInStockRouter(t, inventory.InStockFilterShow)
	for _, step := range []struct {
		target, cache string
	}{
		{"/products?in_stock=1", "MISS"},
		{"/products", "MISS"},
		{"/products?in_stock=1&utm_source=x", "HIT"},
		{"/search?q=oak&in_stock=1", "MISS"},
		{"/categories/desks?in_stock=1", ""},
	} {
		if got := fpcGet(router, step.target); step.cache != "" && got != step.cache {
			t.Fatalf("%s: cache = %q, want %q", step.target, got, step.cache)
		}
	}
	want := []bool{true, false, true}
	if len(*asked) < len(want) {
		t.Fatalf("search calls = %v", *asked)
	}
	for i, w := range want {
		if (*asked)[i] != w {
			t.Fatalf("search call %d in_stock = %v, want %v (all: %v)", i, (*asked)[i], w, *asked)
		}
	}
}

// With the shop default on, in_stock=0 must reach the handler to turn it off.
func TestFullPageCache_InStockDefaultOnCanBeTurnedOff(t *testing.T) {
	router, asked := fpcInStockRouter(t, inventory.InStockFilterOn)
	fpcGet(router, "/products")
	if got := fpcGet(router, "/products?in_stock=0"); got != "MISS" {
		t.Fatalf("in_stock=0 cache = %q, want its own entry", got)
	}
	if len(*asked) != 2 || !(*asked)[0] || (*asked)[1] {
		t.Fatalf("search in_stock per call = %v, want [true false]", *asked)
	}
}
