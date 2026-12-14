package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	checkoutMethodApp "github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

type weightCartReader struct{ owner string }

func (r weightCartReader) GetCart(_ context.Context, cartID, customerID string) (*cart.Cart, error) {
	if customerID != r.owner {
		return nil, apperror.Forbidden("cannot access another customer's cart")
	}
	return &cart.Cart{ID: cartID, CustomerID: r.owner, Items: []cart.Item{{VariantID: "v1", Quantity: 2}}}, nil
}

type capturingWeightProvider struct{ req shipping.QuoteRequest }

func (p *capturingWeightProvider) Method() shipping.ShippingMethod { return shipping.MethodFlatRate }

func (p *capturingWeightProvider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	p.req = req
	return shipping.ShippingRate{Cost: shared.MustNewMoney(500, "USD"), Label: "Flat"}, nil
}

// PR-1992: the rate quote returns the caller's cart weight and sends it to
// the shipping method; another customer's cart is "weight unknown".
func TestShippingRates_CartWeight(t *testing.T) {
	grams := int64(1250)
	provider := &capturingWeightProvider{}
	registry := shipping.NewProviderRegistry()
	if err := registry.Register(provider, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}
	products := &mockVariantProductRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		return &catalog.Product{ID: id, Type: catalog.TypeSimple, HasWeight: true, WeightGrams: &grams}, nil
	}}
	variants := &mockVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "p1"}, nil
	}}
	h := storefront.NewShippingRatesHandler(checkoutMethodApp.NewAvailability(registry, nil, nil)).
		WithCartWeight(weightCartReader{owner: "cust-1"}, products, variants)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/shipping/rates", h.List())

	for _, tc := range []struct {
		user        string
		wantGrams   float64
		wantUnknown bool
	}{
		{user: "cust-1", wantGrams: 2500},
		{user: "cust-2", wantGrams: 0, wantUnknown: true},
	} {
		rec := httptest.NewRecorder()
		req := testhelper.CustomerRequest(httptest.NewRequest("GET", "/api/v1/shipping/rates?order_id=cart-1&currency=USD&item_count=2", nil), tc.user)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d %s", tc.user, rec.Code, rec.Body.String())
		}
		data := parseShippingBody(t, rec)["data"].(map[string]interface{})
		if data["weight_grams"].(float64) != tc.wantGrams || data["weight_unknown"].(bool) != tc.wantUnknown {
			t.Fatalf("%s: weight = %v/%v, want %v/%v", tc.user, data["weight_grams"], data["weight_unknown"], tc.wantGrams, tc.wantUnknown)
		}
		if provider.req.WeightKnown == tc.wantUnknown || float64(provider.req.WeightGrams) != tc.wantGrams {
			t.Fatalf("%s: provider got %d/%v", tc.user, provider.req.WeightGrams, provider.req.WeightKnown)
		}
	}
}
