package storefront_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	checkoutMethodApp "github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/application/composition"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/manualpay"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type liveCheckoutShippingSettings struct {
	method.Repository
	rows []method.Settings
}

func (s *liveCheckoutShippingSettings) ListForStore(context.Context, method.Kind, string) ([]method.Settings, error) {
	return s.rows, nil
}

type checkoutVoucherTestStep struct{ amount int64 }

func (*checkoutVoucherTestStep) Name() string { return "test_voucher" }
func (s *checkoutVoucherTestStep) Apply(_ context.Context, p *pricing.PricingContext) error {
	if s.amount == 0 {
		return nil
	}
	discount, err := pricing.NewAdjustment(pricing.AdjustmentDiscount, "voucher", shared.MustNewMoney(s.amount, p.Currency))
	if err != nil {
		return err
	}
	p.Adjustments = append(p.Adjustments, discount)
	return nil
}

func TestCheckoutConfirm_RefreshesShippingOptionsWhenSelectionBecomesInvalid(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		voucher       bool
	}{
		{"method disabled after selection", "The selected shipping method is unavailable.", false},
		{"voucher puts order below minimum", "Your order total is outside the limits for the selected shipping method.", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := store.WithStore(context.Background(), &store.Store{ID: "de", Currency: "EUR"})
			products := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
				return &catalog.Product{ID: id, Name: "Widget", Slug: "widget"}, nil
			}}
			variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
				return &catalog.Variant{ID: id, ProductID: "prod-1", SKU: "SKU-1", Name: "Widget"}, nil
			}}
			cartSvc, carts, prices := newStorefrontCartService()
			prices.set("var-1", "EUR", 1500)
			current, err := cartSvc.CreateCart(ctx, "", "EUR")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cartSvc.AddItem(ctx, current.ID, "", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
				t.Fatal(err)
			}

			shippingReg := testStorefrontShippingRegistry()
			backup := checkoutBackupProvider{}
			if err := shippingReg.Register(backup, method.Schema{DefaultEnabled: true, DefaultTitle: "Parcel locker", DefaultSortOrder: 30}); err != nil {
				t.Fatal(err)
			}
			enabled, min := true, int64(1000)
			repo := &liveCheckoutShippingSettings{rows: []method.Settings{{Code: "flat_rate", StoreID: "de", Enabled: &enabled, MinOrderTotal: &min}}}
			availability := checkoutMethodApp.NewAvailability(shippingReg, repo, nil)
			voucher := &checkoutVoucherTestStep{}
			recalc := checkoutApp.NewRecalculatePricingStep(pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), voucher, pricing.NewFinalizeStep()))
			log := logger.NewWithWriter(io.Discard, "error")
			workflow := checkoutApp.NewWorkflow([]checkoutApp.Step{
				checkoutApp.NewValidateCartStep(variants, products, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock()),
				recalc, checkoutApp.NewQuoteShippingStep(availability),
			}, event.NewBus(log), log)
			checkout := checkoutApp.NewService(carts, carts, workflow, log).WithShippingPricing(recalc)
			h := withCheckoutFlash(storefront.NewStorefrontHandler(createTestTheme(t), products, newStorefrontCategoryMock(),
				composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
				WithCart(variants, cartSvc).WithCheckout(availability, testPaymentRegistry(manualpay.NewProvider()), checkout))
			router := newStorefrontRouter(h)
			cartCookie := &http.Cookie{Name: "shopanda_storefront_cart", Value: current.ID}
			address := httptest.NewRequest(http.MethodGet, "/checkout/address", nil).WithContext(ctx)
			address.AddCookie(cartCookie)
			addressRec := httptest.NewRecorder()
			router.ServeHTTP(addressRec, address)
			var csrf *http.Cookie
			for _, cookie := range addressRec.Result().Cookies() {
				if cookie.Name == "shopanda_csrf" {
					csrf = cookie
					break
				}
			}
			if csrf == nil {
				t.Fatalf("no CSRF cookie: %d %s", addressRec.Code, addressRec.Body.String())
			}
			form := url.Values{
				"csrf_token": {csrf.Value}, "contact_email": {"guest@example.com"}, "first_name": {"Ada"}, "last_name": {"Lovelace"},
				"street": {"1 Logic Lane"}, "city": {"Berlin"}, "postcode": {"10115"}, "country": {"DE"},
				"shipping_method": {"flat_rate"}, "payment_method": {"manual"},
			}
			post := func(path string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode())).WithContext(ctx)
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.AddCookie(csrf)
				req.AddCookie(cartCookie)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}
			preview := post("/checkout/shipping")
			if preview.Code != http.StatusOK || !strings.Contains(preview.Body.String(), "Flat Rate Shipping") {
				t.Fatalf("initial shipping preview: %d %s", preview.Code, preview.Body.String())
			}
			if tc.voucher {
				voucher.amount = 600
			} else {
				enabled = false
			}
			confirm := post("/checkout/confirm")
			body := confirm.Body.String()
			if confirm.Code != http.StatusUnprocessableEntity || !strings.Contains(body, tc.message) ||
				!strings.Contains(body, "Parcel locker") || strings.Contains(body, "Flat Rate Shipping") {
				t.Fatalf("unexpected repriced shipping page: %d %s", confirm.Code, body)
			}
		})
	}
}

type checkoutBackupProvider struct{}

func (checkoutBackupProvider) Method() shipping.ShippingMethod { return "locker" }
func (checkoutBackupProvider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	return shipping.ShippingRate{Cost: shared.MustNewMoney(700, req.Currency)}, nil
}
