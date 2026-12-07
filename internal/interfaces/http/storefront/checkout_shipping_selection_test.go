package storefront_test

import (
	"context"
	"errors"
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
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type liveCheckoutShippingSettings struct {
	method.Repository
	rows []method.Settings
	err  error
}

func (s *liveCheckoutShippingSettings) ListForStore(context.Context, method.Kind, string) ([]method.Settings, error) {
	return s.rows, s.err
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

type checkoutConflictTestStep struct{ onConflict func() }

func (checkoutConflictTestStep) Name() string { return "test_conflict" }
func (s checkoutConflictTestStep) Execute(context.Context, *checkoutApp.Context) error {
	s.onConflict()
	return apperror.Conflict("checkout conflict")
}

func TestCheckoutConfirm_RefreshesShippingOptionsWhenSelectionBecomesInvalid(t *testing.T) {
	for _, tc := range []struct {
		name, message                                                              string
		voucher, disable, badPayment                                               bool
		conflict                                                                   bool
		refreshFails, emptyMethod, noRates, deletedProduct, changeMethodOnConflict bool
	}{
		{name: "method disabled after selection", message: "The selected shipping method is unavailable.", disable: true},
		{name: "voucher puts order below minimum", message: "Your order total is outside the limits for the selected shipping method.", voucher: true},
		{name: "retry after checkout conflict keeps selected rate", message: "checkout conflict", conflict: true},
		{name: "invalid payment keeps selected rate", message: "Select a valid payment method to continue.", badPayment: true},
		{name: "failed refresh returns server error", message: "Sorry, something went wrong.", badPayment: true, refreshFails: true},
		{name: "omitted method with two rates", message: "Select a shipping method to continue.", emptyMethod: true},
		{name: "omitted method with zero rates", message: "No shipping method is available for this cart right now.", emptyMethod: true, noRates: true},
		{name: "deleted product on shipping step", message: "A product in your cart is no longer available.", deletedProduct: true},
		{name: "method lost after conflict preserves original message", message: "checkout conflict", conflict: true, changeMethodOnConflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := store.WithStore(context.Background(), &store.Store{ID: "de", Currency: "EUR"})
			deleted := false
			products := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
				if deleted {
					return nil, nil
				}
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
			if err := shippingReg.Register(backup, method.Schema{DefaultEnabled: true, DefaultTitle: "Parcel locker", DefaultSortOrder: 5}); err != nil {
				t.Fatal(err)
			}
			enabled, lockerEnabled, min := true, true, int64(1000)
			repo := &liveCheckoutShippingSettings{rows: []method.Settings{{Code: "flat_rate", StoreID: "de", Enabled: &enabled, MinOrderTotal: &min}, {Code: "locker", Enabled: &lockerEnabled}}}
			availability := checkoutMethodApp.NewAvailability(shippingReg, repo, nil)
			voucher := &checkoutVoucherTestStep{}
			recalc := checkoutApp.NewRecalculatePricingStep(pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), voucher, pricing.NewFinalizeStep()))
			log := logger.NewWithWriter(io.Discard, "error")
			steps := []checkoutApp.Step{
				checkoutApp.NewValidateCartStep(variants, products, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock()),
				recalc, checkoutApp.NewQuoteShippingStep(availability),
			}
			if tc.conflict {
				steps = append(steps, checkoutConflictTestStep{onConflict: func() {
					if tc.changeMethodOnConflict {
						enabled = false
					}
				}})
			}
			workflow := checkoutApp.NewWorkflow(steps, event.NewBus(log), log)
			taxLookup, _, _ := newKitCartService(products, variants, cartApp.EmptyBundleComponents())
			checkout := checkoutApp.NewService(carts, carts, workflow, log).WithShippingPricing(recalc, taxLookup.ResolvePricingTaxClasses)
			h := withCheckoutFlash(storefront.NewStorefrontHandler(createTestTheme(t), products, newStorefrontCategoryMock(),
				composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
				WithCart(variants, cartSvc).WithCheckout(availability, testPaymentRegistry(manualpay.NewProvider(), pendingStripeProviderStub{}), checkout))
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
			}
			if tc.disable {
				enabled = false
			}
			if tc.badPayment {
				form.Set("payment_method", "missing")
			}
			if tc.refreshFails {
				repo.err = errors.New("private database error")
			}
			if tc.emptyMethod {
				form.Del("shipping_method")
			}
			if tc.noRates {
				enabled, lockerEnabled = false, false
			}
			if tc.deletedProduct {
				deleted = true
				shipping := post("/checkout/shipping")
				body := shipping.Body.String()
				if shipping.Code != http.StatusUnprocessableEntity || !strings.Contains(body, tc.message) || strings.Contains(body, "product for variant") {
					t.Fatalf("deleted product returned an unsafe response: %d %s", shipping.Code, body)
				}
				return
			}
			confirm := post("/checkout/confirm")
			body := confirm.Body.String()
			if tc.refreshFails {
				if confirm.Code != http.StatusInternalServerError || !strings.Contains(body, tc.message) || strings.Contains(body, "private database error") {
					t.Fatalf("failed refresh returned unexpected response: %d %s", confirm.Code, body)
				}
				return
			}
			if tc.emptyMethod || tc.changeMethodOnConflict {
				wantStatus := http.StatusUnprocessableEntity
				if tc.changeMethodOnConflict {
					wantStatus = http.StatusConflict
				}
				if confirm.Code != wantStatus || !strings.Contains(body, tc.message) || strings.Contains(body, "Parcel locker") == tc.noRates {
					t.Fatalf("unexpected shipping selection response: %d %s", confirm.Code, body)
				}
				return
			}
			if tc.conflict || tc.badPayment {
				wantStatus := http.StatusUnprocessableEntity
				if tc.conflict {
					wantStatus = http.StatusConflict
				}
				if confirm.Code != wantStatus || !strings.Contains(body, tc.message) ||
					!strings.Contains(body, `name="shipping_method" value="flat_rate"`) || !strings.Contains(body, "5.00") {
					t.Fatalf("payment retry lost the selected rate: %d %s", confirm.Code, body)
				}
				return
			}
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
