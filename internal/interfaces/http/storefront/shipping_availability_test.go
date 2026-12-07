package storefront

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	app "github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type availabilitySettings struct {
	method.Repository
	rows []method.Settings
	err  error
}

func (r availabilitySettings) ListForStore(context.Context, method.Kind, string) ([]method.Settings, error) {
	return r.rows, r.err
}

type availabilityProvider struct{}

func (availabilityProvider) Method() shipping.ShippingMethod { return "locker" }
func (availabilityProvider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	return shipping.ShippingRate{Cost: shared.MustNewMoney(700, req.Currency), Label: "fallback"}, nil
}

func TestShippingRatesStoreSettings(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(availabilityProvider{}, method.Schema{DefaultEnabled: true, DefaultTitle: "Locker"}); err != nil {
		t.Fatal(err)
	}
	title, order, min, countries := "Kurier", 20, int64(10000), []string{"PL"}
	repo := availabilitySettings{rows: []method.Settings{{Code: "flat_rate", StoreID: "pl", Title: &title, SortOrder: &order, MinOrderTotal: &min, AllowedCountries: &countries, Fields: map[string]any{"amount": int64(1500)}}}}
	availability := app.NewAvailability(reg, repo, nil)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	t.Run("storefront uses configured order and labels", func(t *testing.T) {
		h := NewStorefrontHandler(nil, nil, nil, nil, nil, nil).WithCheckout(availability, nil, nil)
		req := httptest.NewRequest(http.MethodGet, "/checkout/shipping", nil).WithContext(ctx)
		rates, err := h.checkoutRates(req, &cart.Cart{ID: "cart", Currency: "PLN"}, "PL", shared.MustNewMoney(12000, "PLN"))
		if err != nil || len(rates) != 2 || rates[0].Method != "locker" || rates[1].Label != "Kurier" || rates[1].Method != "flat_rate" {
			t.Fatalf("rates=%+v, error=%v", rates, err)
		}
	})
	t.Run("rates API filters country and defers total", func(t *testing.T) {
		handler := NewShippingRatesHandler(availability)
		for _, tc := range []struct {
			country string
			want    int
		}{{"DE", 1}, {"PL", 2}, {"", 2}} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/shipping/rates?order_id=cart&currency=PLN&item_count=1&country="+tc.country, nil).WithContext(ctx)
			rec := httptest.NewRecorder()
			handler.List().ServeHTTP(rec, req)
			var body struct {
				Data struct{ Rates []rateResponse }
			}
			err := json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != http.StatusOK || err != nil || len(body.Data.Rates) != tc.want {
				t.Fatalf("%s: code=%d body=%s err=%v", tc.country, rec.Code, rec.Body.String(), err)
			}
			if tc.want == 2 && (body.Data.Rates[1].Label != "Kurier" || body.Data.Rates[1].Cost != 1500) {
				t.Fatalf("%s: rates=%+v", tc.country, body.Data.Rates)
			}
		}
	})
	t.Run("rates API rejects invalid country and mismatched currency", func(t *testing.T) {
		for _, query := range []string{"currency=PLN&country=POL", "currency=EUR&country=PL"} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/shipping/rates?order_id=cart&item_count=1&"+query, nil).WithContext(ctx)
			rec := httptest.NewRecorder()
			NewShippingRatesHandler(availability).List().ServeHTTP(rec, req)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("rates API reports settings failure", func(t *testing.T) {
		handler := NewShippingRatesHandler(app.NewAvailability(reg, availabilitySettings{err: errors.New("database unavailable")}, nil))
		rec := httptest.NewRecorder()
		handler.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/shipping/rates?order_id=cart&currency=PLN&item_count=1", nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}

func TestCheckoutShippingResumeFallsBackOnUnavailableMethods(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(false)); err != nil {
		t.Fatal(err)
	}
	h := NewStorefrontHandler(nil, nil, nil, nil, nil, nil).WithCheckout(app.NewAvailability(reg, nil, nil), nil, nil).WithAccountSecurity("test-secret", time.Minute)
	token, err := h.security.checkoutResumeToken("customer", storefrontCheckoutResumeState{
		Step: "shipping", Address: StorefrontCheckoutAddress{FirstName: "Ada", LastName: "Lovelace", Street: "1 Logic Lane", City: "Berlin", Postcode: "10115", Country: "DE"},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/checkout/address?"+url.Values{storefrontCheckoutResumeQueryParam: {token}}.Encode(), nil)
	rec := httptest.NewRecorder()
	resumed := h.renderCheckoutResume(rec, req, &cart.Cart{ID: "cart", Currency: "EUR"}, "customer", StorefrontCheckoutPageData{
		NeedsShipping: true, Summary: StorefrontCartSummary{subtotal: shared.MustNewMoney(1200, "EUR")},
	})
	if resumed || rec.Body.Len() != 0 {
		t.Fatalf("unavailable resume rendered a response: %v %s", resumed, rec.Body.String())
	}
}

func TestShippingPreviewWithoutCheckoutWarnsOnce(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h := NewStorefrontHandler(nil, nil, nil, nil, nil, nil).WithCheckout(app.NewAvailability(reg, nil, nil), nil, nil).WithLog(logger.NewWithWriter(&logs, "warn"))
	req := httptest.NewRequest(http.MethodGet, "/checkout/shipping", nil)
	for range 2 {
		if _, err := h.checkoutRates(req, &cart.Cart{ID: "cart", Currency: "EUR"}, "DE", shared.MustNewMoney(1200, "EUR")); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Count(logs.String(), "storefront.checkout.shipping_pricing_preview_unwired"); got != 1 {
		t.Fatalf("got %d warnings: %s", got, logs.String())
	}
}
