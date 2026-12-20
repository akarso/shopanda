package storefront_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/composition"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// cartTaxRates: DE standard 23%, reduced 8%; FR standard 20%, reduced 5.5%.
type cartTaxRates struct{ tax.RateRepository }

func (cartTaxRates) FindByCountryClassAndStore(_ context.Context, country, class, storeID string) (*tax.TaxRate, error) {
	if storeID != "" {
		return nil, nil
	}
	bps := map[string]int{"DE/standard": 2300, "DE/reduced": 800, "FR/standard": 2000, "FR/reduced": 550}[country+"/"+class]
	if bps == 0 {
		return nil, nil
	}
	return &tax.TaxRate{Country: country, Class: class, Rate: bps}, nil
}

type cartTaxConfig map[string]interface{}

func (c cartTaxConfig) Get(_ context.Context, key string) (interface{}, error) { return c[key], nil }

type cartTaxCase struct {
	cfg     cartTaxConfig
	country string
	wired   bool
}

// cartTaxPage renders /cart with var-1 (10.00 × 2, standard) and var-2
// (5.00 × 1, reduced) for an en-US store in the given country.
func cartTaxPage(t *testing.T, c cartTaxCase) string {
	t.Helper()
	repo := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		return &catalog.Product{ID: id, Name: "Item " + id, Slug: id}, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "p-" + id, SKU: id}, nil
	}}
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("var-1", "USD", 1000)
	prices.set("var-2", "USD", 500)
	ctx := context.Background()
	current, err := cartSvc.CreateCart(ctx, "", "USD")
	if err != nil {
		t.Fatal(err)
	}
	for variant, qty := range map[string]int{"var-1": 2, "var-2": 1} {
		if _, err := cartSvc.AddItem(ctx, current.ID, "", variant, qty, cartApp.AddItemOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	log := logger.NewWithWriter(io.Discard, "error")
	recalc := checkoutApp.NewRecalculatePricingStep(pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(cartTaxRates{}, tax.TaxClassStandard)),
		pricing.NewFinalizeStep(),
	))
	classes := func(_ context.Context, _ *cart.Cart, meta map[string]interface{}) error {
		meta["tax_classes"] = map[string]string{"var-1": tax.TaxClassStandard, "var-2": "reduced"}
		return nil
	}
	checkout := checkoutApp.NewService(carts, carts, checkoutApp.NewWorkflow(nil, event.NewBus(log), log), log).
		WithPricingPreview(recalc, classes).
		WithTaxConfig(c.cfg)
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithCheckout(nil, nil, checkout)
	if c.wired {
		h = h.WithShelfTax(appPricing.NewShelfTaxResolver(cartTaxRates{}, c.cfg))
	}
	st := &store.Store{ID: "s1", Language: "en", Country: c.country, Currency: "USD"}
	req := httptest.NewRequest(http.MethodGet, "/cart", nil)
	req = req.WithContext(store.WithStore(req.Context(), st))
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: current.ID})
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// usd formats minor units the way an en store in country shows them.
func usd(country string, minor int64) string {
	return locale.New(locale.Tag("en", country)).Money(shared.MustNewMoney(minor, "USD"))
}

func vatLabel(country string, bps int) string {
	return "VAT " + locale.New(locale.Tag("en", country)).Percent(bps) + "%"
}

var betweenTags = regexp.MustCompile(`>\s+<`)

func summaryRow(label, amount string) string {
	return `<span>` + label + `</span><strong>` + amount + `</strong>`
}

func assertCartTax(t *testing.T, body string, want, absent []string) {
	t.Helper()
	body = betweenTags.ReplaceAllString(body, "><")
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q", w)
		}
	}
	for _, a := range absent {
		if strings.Contains(body, a) {
			t.Errorf("unexpected %q", a)
		}
	}
	if t.Failed() {
		start := strings.Index(body, `class="cart-table"`)
		if start < 0 {
			start = 0
		}
		t.Logf("body:\n%s", body[start:])
	}
}

// PR-1913i: entered prices without VAT show gross lines and a Net / VAT per
// rate / total breakdown that adds up.
func TestStorefrontCart_TaxExclusiveStore(t *testing.T) {
	body := cartTaxPage(t, cartTaxCase{cfg: cartTaxConfig{"tax.included": false}, country: "DE", wired: true})
	assertCartTax(t, body, []string{
		usd("DE", 1230), usd("DE", 2460), usd("DE", 540),
		summaryRow("Subtotal", usd("DE", 3000)),
		summaryRow("Net", usd("DE", 2500)),
		summaryRow(vatLabel("DE", 2300), usd("DE", 460)),
		summaryRow(vatLabel("DE", 800), usd("DE", 40)),
		summaryRow("Products total", usd("DE", 3000)),
	}, []string{usd("DE", 2000), "Discount"})
}

// Prices with VAT inside keep their lines; the breakdown takes the VAT out.
func TestStorefrontCart_TaxInclusiveStore(t *testing.T) {
	body := cartTaxPage(t, cartTaxCase{cfg: cartTaxConfig{"tax.included": true}, country: "DE", wired: true})
	assertCartTax(t, body, []string{
		usd("DE", 1000), usd("DE", 2000), usd("DE", 500),
		summaryRow("Subtotal", usd("DE", 2500)),
		summaryRow("Net", usd("DE", 2089)),
		summaryRow(vatLabel("DE", 2300), usd("DE", 374)),
		summaryRow(vatLabel("DE", 800), usd("DE", 37)),
		summaryRow("Products total", usd("DE", 2500)),
	}, nil)
}

// The rate follows the country (FR: 20% and 5.5%).
func TestStorefrontCart_TaxRateFollowsCountry(t *testing.T) {
	body := cartTaxPage(t, cartTaxCase{cfg: cartTaxConfig{"tax.included": false}, country: "FR", wired: true})
	assertCartTax(t, body, []string{
		usd("FR", 1200), usd("FR", 2400), usd("FR", 528),
		summaryRow(vatLabel("FR", 2000), usd("FR", 400)),
		summaryRow(vatLabel("FR", 550), usd("FR", 28)),
		summaryRow("Products total", usd("FR", 2928)),
	}, []string{vatLabel("FR", 2300)})
}

// All display switches off: gross lines, no breakdown.
func TestStorefrontCart_TaxSwitchesOff(t *testing.T) {
	cfg := cartTaxConfig{"tax.included": false, "tax.display_tax_rate": false}
	body := cartTaxPage(t, cartTaxCase{cfg: cfg, country: "DE", wired: true})
	assertCartTax(t, body, []string{usd("DE", 2460), summaryRow("Subtotal", usd("DE", 3000))}, []string{"summary-tax", "Products total"})
}

// Not wired, or a country with no rate: lines as entered, no breakdown rows
// with VAT.
func TestStorefrontCart_TaxFallbacks(t *testing.T) {
	body := cartTaxPage(t, cartTaxCase{cfg: cartTaxConfig{"tax.included": false}, country: "DE"})
	assertCartTax(t, body, []string{usd("DE", 2000), summaryRow("Subtotal", usd("DE", 2500))}, []string{"summary-tax", usd("DE", 2460)})
	body = cartTaxPage(t, cartTaxCase{cfg: cartTaxConfig{"tax.included": false}, country: "US", wired: true})
	assertCartTax(t, body, []string{usd("US", 2000), summaryRow("Subtotal", usd("US", 2500)), summaryRow("Net", usd("US", 2500))}, []string{"VAT "})
}

// PR-1913e: a listing card uses the product's own tax class from the
// catalog (search hits do not carry it).
func TestStorefrontListing_CardUsesProductTaxClass(t *testing.T) {
	searchEngine := &mockSearchEngine{searchFn: func(context.Context, search.SearchQuery) (search.SearchResult, error) {
		return search.SearchResult{Products: []search.Product{
			{ID: "book", Name: "Book", Slug: "book", Price: 1000, InStock: true, Status: "active", Type: "simple"},
			{ID: "pen", Name: "Pen", Slug: "pen", Price: 1000, InStock: true, Status: "active", Type: "simple"},
		}, Total: 2}, nil
	}}
	repo := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		p := &catalog.Product{ID: id, Name: id, Slug: id, Type: catalog.TypeSimple, Status: catalog.StatusActive}
		if id == "book" {
			p.TaxClass = "reduced"
		}
		return p, nil
	}}
	cfg := cartTaxConfig{"tax.included": false}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine).
		WithShelfTax(appPricing.NewShelfTaxResolver(cartTaxRates{}, cfg))
	st := &store.Store{ID: "s1", Language: "en", Country: "DE", Currency: "USD"}
	req := httptest.NewRequest(http.MethodGet, "/products", nil)
	req = req.WithContext(store.WithStore(req.Context(), st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := betweenTags.ReplaceAllString(rec.Body.String(), "><")
	book := `<strong class="product-card__price">` + usd("DE", 1080) + `</strong><span class="product-card__tax muted-note">incl. 8% VAT</span>`
	pen := `<strong class="product-card__price">` + usd("DE", 1230) + `</strong><span class="product-card__tax muted-note">incl. 23% VAT</span>`
	if !strings.Contains(body, book) || !strings.Contains(body, pen) {
		t.Fatalf("cards:\n%s", body)
	}
}
