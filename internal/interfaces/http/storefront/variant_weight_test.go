package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1992: variant weight is entered in kg ("1,25") and stored in grams;
// an empty value clears the override; a bad value is a readable 422.
func TestVariantHandler_WeightKgToGrams(t *testing.T) {
	stored := int64(500)
	var updated *catalog.Variant
	varRepo := &mockVariantRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
			w := stored
			return &catalog.Variant{ID: id, ProductID: "prod-1", SKU: "S", WeightGrams: &w, Attributes: map[string]interface{}{}}, nil
		},
		updateFn: func(_ context.Context, v *catalog.Variant) error { updated = v; return nil },
		createFn: func(_ context.Context, v *catalog.Variant) error { updated = v; return nil },
	}
	h := storefront.NewVariantHandler(&mockVariantProductRepo{findByIDFn: productFinder()}, varRepo, testVariantBus())
	router := newVariantRouter(h)

	do := func(method, path string, body map[string]interface{}) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, variantBody(t, body)))
		return rec
	}

	rec := do("POST", "/api/v1/admin/products/prod-1/variants", map[string]interface{}{"sku": "N", "weight": "1,25"})
	if rec.Code != http.StatusCreated || updated.WeightGrams == nil || *updated.WeightGrams != 1250 {
		t.Fatalf("create: status %d weight %v", rec.Code, updated.WeightGrams)
	}
	rec = do("PUT", "/api/v1/admin/products/prod-1/variants/v1", map[string]interface{}{"sku": "S"})
	if rec.Code != http.StatusOK || updated.WeightGrams == nil || *updated.WeightGrams != 500 {
		t.Fatalf("omitted weight must keep 500 g: status %d weight %v", rec.Code, updated.WeightGrams)
	}
	rec = do("PUT", "/api/v1/admin/products/prod-1/variants/v1", map[string]interface{}{"weight": ""})
	if rec.Code != http.StatusOK || updated.WeightGrams != nil {
		t.Fatalf("empty weight must clear: status %d weight %v", rec.Code, updated.WeightGrams)
	}
	rec = do("PUT", "/api/v1/admin/products/prod-1/variants/v1", map[string]interface{}{"weight": "1,2345"})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "kilograms") {
		t.Fatalf("bad weight: status %d body %s", rec.Code, rec.Body.String())
	}
}
