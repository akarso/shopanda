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
	"github.com/akarso/shopanda/internal/domain/store"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontListing_PriceRangeIsFirstAndNumberAttributeSlides(t *testing.T) {
	var captured search.SearchQuery
	searchEngine := &mockSearchEngine{searchFn: func(_ context.Context, query search.SearchQuery) (search.SearchResult, error) {
		captured = query
		return search.SearchResult{
			Products:      []search.Product{{Name: "Lamp", Slug: "lamp", Price: 2500}},
			Total:         1,
			HasPriceRange: true,
			PriceMin:      1000,
			PriceMax:      8000,
			Facets: map[string][]search.FacetValue{
				"color": {{Value: "White", Count: 2}},
			},
			AttributeRanges: map[string]search.AttributeRange{
				"weight_g": {Min: "100", Max: "900"},
			},
		}, nil
	}}
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		&mockStorefrontCategoryRepo{findAllFn: func(context.Context) ([]catalog.Category, error) {
			return nil, nil
		}},
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		searchEngine,
	).WithLayeredNavAttributes(&mockLayeredNavAttributeLister{attrs: []catalog.Attribute{
		{Code: "weight_g", Label: "Weight (g)", Type: catalog.AttributeTypeNumber, UseInLayeredNav: true},
		{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect, UseInLayeredNav: true},
	}})

	st := testStore(t)
	req := httptest.NewRequest(http.MethodGet, "/products?price_min=10&price_max=40&range_min_weight_g=200&range_max_weight_g=500", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	priceAt := strings.Index(body, `class="eyebrow">Price`)
	weightAt := strings.Index(body, `class="eyebrow">Weight (g)`)
	colorAt := strings.Index(body, `class="eyebrow">Color`)
	if priceAt < 0 || weightAt < 0 || colorAt < 0 || !(priceAt < weightAt && weightAt < colorAt) {
		t.Fatalf("filter order price=%d weight=%d color=%d", priceAt, weightAt, colorAt)
	}
	for _, needle := range []string{
		`value="10.00"`,
		`value="40.00"`,
		`min="10.00"`,
		`max="80.00"`,
		`value="200"`,
		`value="500"`,
		`step="1"`,
		"Clear",
		"Lamp",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
	if strings.Contains(body, "attr_weight_g=") {
		t.Fatal("weight rendered as an exact-value chip")
	}
	if !strings.Contains(body, "price_min=10") {
		t.Fatal("color chip dropped the price bound")
	}

	price, _ := captured.Filters["price"].(map[string]interface{})
	if price["gte"] != int64(1000) || price["lte"] != int64(4000) {
		t.Fatalf("price filter = %#v", captured.Filters["price"])
	}
	ranges, _ := captured.Filters["ranges"].(map[string]interface{})
	weight, _ := ranges["weight_g"].(map[string]interface{})
	if weight["gte"] != "200" || weight["lte"] != "500" {
		t.Fatalf("weight filter = %#v", ranges["weight_g"])
	}
	if len(captured.RangeAttributes) != 1 || captured.RangeAttributes[0] != "weight_g" {
		t.Fatalf("RangeAttributes = %#v", captured.RangeAttributes)
	}
}

// PR-2205: the price filter uses the listing currency's decimals: a JPY
// store shows and reads whole yen, with step 1.
func TestStorefrontListing_PriceRangeJPYDecimals(t *testing.T) {
	var captured search.SearchQuery
	searchEngine := &mockSearchEngine{searchFn: func(_ context.Context, query search.SearchQuery) (search.SearchResult, error) {
		captured = query
		return search.SearchResult{
			Products:      []search.Product{{Name: "Lamp", Slug: "lamp", Price: 2500}},
			Total:         1,
			HasPriceRange: true,
			PriceMin:      1000,
			PriceMax:      8000,
		}, nil
	}}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), &mockStorefrontRepo{},
		&mockStorefrontCategoryRepo{findAllFn: func(context.Context) ([]catalog.Category, error) { return nil, nil }},
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine)
	st := &store.Store{ID: "jp", Language: "ja", Country: "JP", Currency: "JPY"}
	req := httptest.NewRequest(http.MethodGet, "/products?price_min=1500&price_max=4000", nil)
	req = req.WithContext(store.WithStore(req.Context(), st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, needle := range []string{`min="1000"`, `max="8000"`, `value="1500"`, `value="4000"`, `name="price_min" min="1000" max="8000" step="1"`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
	price, _ := captured.Filters["price"].(map[string]interface{})
	if price["gte"] != int64(1500) || price["lte"] != int64(4000) {
		t.Fatalf("price filter = %#v", captured.Filters["price"])
	}
}
