package storefront_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/application/composition"
	pricingApp "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// shelfTaxStub answers every product with one rate and settings.
type shelfTaxStub struct {
	wired bool
	shelf pricingApp.ShelfTax
	err   error
}

func (s shelfTaxStub) ForProduct(context.Context, *catalog.Product, string, string) (pricingApp.ShelfTax, error) {
	return s.shelf, s.err
}

func (s shelfTaxStub) ForProducts(_ context.Context, products []*catalog.Product, _, _ string) (map[string]pricingApp.ShelfTax, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := make(map[string]pricingApp.ShelfTax, len(products))
	for _, p := range products {
		if p != nil {
			out[p.ID] = s.shelf
		}
	}
	return out, nil
}

func shelfStub(rateBps int, included bool, display tax.DisplaySettings) shelfTaxStub {
	return shelfTaxStub{wired: true, shelf: pricingApp.ShelfTax{RateBps: rateBps, Included: included, Display: display}}
}

// shelfProductPage renders a simple 100.00 PLN product with JSON-LD for an
// en-US store (the stub ignores the country).
func shelfProductPage(t *testing.T, stub shelfTaxStub) (string, *captureProductStep) {
	t.Helper()
	pipe := pricedStockPipeline(10000, "PLN", true)
	pipe.AddStep(composition.NewJSONLDProductStep())
	captured := &captureProductStep{}
	pipe.AddStep(captured)
	c := defaultProductCase{
		product: &catalog.Product{
			ID: "mug", Name: "Mug", Slug: "mug",
			Type: catalog.TypeSimple, Status: catalog.StatusActive,
		},
		variants: []catalog.Variant{{ID: "v-mug", ProductID: "mug"}},
		pipe:     pipe,
		shelfTax: stub,
	}
	st := &store.Store{ID: "store-1", Language: "en", Country: "US", Currency: "PLN"}
	req := httptest.NewRequest(http.MethodGet, "/products/mug", nil)
	ctx := cacheapp.ContextWithPageTagBag(store.WithStore(req.Context(), st))
	rec := httptest.NewRecorder()
	defaultProductHandler(t, c).ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	// A wired page carries the tax display tag, also on a fallback.
	if got := hasTag(cacheapp.PageTags(ctx), cacheapp.TaxDisplayTag()); got != stub.wired {
		t.Fatalf("tax display tag = %v, want %v", got, stub.wired)
	}
	return rec.Body.String(), captured
}

func jsonLDPrice(t *testing.T, captured *captureProductStep) string {
	t.Helper()
	for _, b := range captured.ctx.Blocks {
		if b.Type == "jsonld" {
			offers := b.Data["jsonld"].(map[string]interface{})["offers"].(map[string]interface{})
			price, _ := offers["price"].(string)
			return price
		}
	}
	t.Fatal("no jsonld block")
	return ""
}

func taxNote(body string) string {
	start := strings.Index(body, `<p class="product-detail-card__tax">`)
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</p>")
	return body[start : start+end]
}

// PR-1913d: a store whose entered prices exclude VAT shows the gross price
// in the buy box, the Omnibus line and JSON-LD, with the rate under it.
func TestStorefrontProduct_ShelfTax_NetStoreShowsGross(t *testing.T) {
	body, captured := shelfProductPage(t, shelfStub(2300, false, tax.DefaultDisplaySettings()))
	assertBuyBoxAgrees(t, body, "PLN 123.00")
	if !strings.Contains(body, "30 days: PLN 123.00") {
		t.Fatalf("omnibus lowest not gross:\n%s", body)
	}
	if got := jsonLDPrice(t, captured); got != "123.00" {
		t.Fatalf("JSON-LD price = %q, want 123.00", got)
	}
	note := taxNote(body)
	if !strings.Contains(note, "incl. 23% VAT") || strings.Contains(note, "net") || strings.Contains(note, "VAT PLN") {
		t.Fatalf("default note = %q, want the rate only", note)
	}
}

// PR-1913d: a store whose prices include VAT keeps them; the note splits
// the shown price when the switches are on.
func TestStorefrontProduct_ShelfTax_IncludedStoreDetails(t *testing.T) {
	body, captured := shelfProductPage(t, shelfStub(2300, true, tax.DisplaySettings{NetPrice: true, TaxAmount: true, TaxRate: true}))
	assertBuyBoxAgrees(t, body, "PLN 100.00")
	if got := jsonLDPrice(t, captured); got != "100.00" {
		t.Fatalf("JSON-LD price = %q, want 100.00", got)
	}
	note := taxNote(body)
	// PR-2150: rate and amount read as one phrase, then the net price.
	want := "<p class=\"product-detail-card__tax\"><span>incl. 23% VAT (PLN\u00a018.70)</span> <span>PLN\u00a081.30 net</span>"
	if note != want {
		t.Fatalf("note = %q, want %q", note, want)
	}
}

// PR-2150: with the rate and the amount on (net off) the note is one phrase,
// not "incl. 23% VAT VAT PLN 18.70".
func TestStorefrontProduct_ShelfTax_RateWithAmount(t *testing.T) {
	body, _ := shelfProductPage(t, shelfStub(2300, true, tax.DisplaySettings{TaxAmount: true, TaxRate: true}))
	want := "<p class=\"product-detail-card__tax\"><span>incl. 23% VAT (PLN\u00a018.70)</span>"
	if note := taxNote(body); note != want {
		t.Fatalf("note = %q, want %q", note, want)
	}
}

func TestStorefrontProduct_ShelfTax_SwitchesOff(t *testing.T) {
	body, _ := shelfProductPage(t, shelfStub(2300, false, tax.DisplaySettings{}))
	assertBuyBoxAgrees(t, body, "PLN 123.00")
	if note := taxNote(body); note != "" {
		t.Fatalf("note = %q, want none", note)
	}
}

func TestStorefrontProduct_ShelfTax_NetDetailsOfGross(t *testing.T) {
	body, _ := shelfProductPage(t, shelfStub(2300, false, tax.DisplaySettings{NetPrice: true, TaxAmount: true}))
	note := taxNote(body)
	// Amount without the rate keeps "VAT …" (PR-2150).
	want := "<p class=\"product-detail-card__tax\"> <span>PLN\u00a0100.00 net</span> <span>VAT PLN\u00a023.00</span>"
	if note != want {
		t.Fatalf("note = %q, want %q", note, want)
	}
}

// Without a resolver, with a failing one, or with no rate, prices show as
// entered and there is no note.
func TestStorefrontProduct_ShelfTax_FallsBackToEntered(t *testing.T) {
	for name, stub := range map[string]shelfTaxStub{
		"not wired": {},
		"error":     {wired: true, err: errors.New("rates down")},
		"no rate":   shelfStub(0, false, tax.DefaultDisplaySettings()),
	} {
		t.Run(name, func(t *testing.T) {
			body, captured := shelfProductPage(t, stub)
			assertBuyBoxAgrees(t, body, "PLN 100.00")
			if got := jsonLDPrice(t, captured); got != "100.00" {
				t.Fatalf("JSON-LD price = %q", got)
			}
			if note := taxNote(body); note != "" {
				t.Fatalf("note = %q, want none", note)
			}
		})
	}
}

// A price range is converted end to end and gets the rate only.
func TestStorefrontProduct_ShelfTax_RangeRateOnly(t *testing.T) {
	pipe := catalogPricePipeline()
	pipe.AddStep(offerInStockStep{})
	c := defaultProductCase{
		product: &catalog.Product{
			ID: "shirt", Name: "Shirt", Slug: "shirt",
			Type: catalog.TypeConfigurable, Status: catalog.StatusActive,
		},
		variants: []catalog.Variant{{ID: "v-red", ProductID: "shirt"}, {ID: "v-blue", ProductID: "shirt"}},
		pipe:     pipe,
		options: stubStorefrontOptions{rows: []catalog.ConfigurableOption{
			{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}}},
		}},
		bindings: []catalog.ConfigurableVariantBinding{
			{VariantID: "v-red", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}}},
			{VariantID: "v-blue", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "blue"}}},
		},
		prices:   map[string]int64{"v-red": 1000, "v-blue": 2500},
		shelfTax: shelfStub(2000, false, tax.DisplaySettings{NetPrice: true, TaxAmount: true, TaxRate: true}),
	}
	st := &store.Store{ID: "store-2", Language: "en", Country: "US", Currency: "EUR"}
	req := httptest.NewRequest(http.MethodGet, "/products/shirt", nil)
	req = req.WithContext(store.WithStore(req.Context(), st))
	rec := httptest.NewRecorder()
	defaultProductHandler(t, c).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	assertBuyBoxAgrees(t, body, "From €12.00 to €30.00")
	if note := taxNote(body); !strings.Contains(note, "incl. 20% VAT") || strings.Contains(note, "net") {
		t.Fatalf("range note = %q, want the rate only", note)
	}
}

// PR-1913h: listing cards of a net-entry store show the gross price and
// the rate note, and the page carries the tax display tag.
func TestStorefrontListing_ShelfTaxCards(t *testing.T) {
	render := func(stub shelfTaxStub) (string, []string) {
		searchEngine := &mockSearchEngine{searchFn: func(context.Context, search.SearchQuery) (search.SearchResult, error) {
			return search.SearchResult{Products: []search.Product{{
				ID: "p1", Name: "Wireless Mouse", Slug: "wireless-mouse", Price: 4999, InStock: true, Status: "active", Type: "simple",
			}}, Total: 1}, nil
		}}
		h := storefront.NewStorefrontHandler(loadDefaultTheme(t), &mockStorefrontRepo{}, newStorefrontCategoryMock(),
			composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), searchEngine)
		if stub.wired {
			h = h.WithShelfTax(stub)
		}
		st := testStore(t)
		req := httptest.NewRequest(http.MethodGet, "/products", nil)
		ctx := cacheapp.ContextWithPageTagBag(store.WithStore(req.Context(), &st))
		rec := httptest.NewRecorder()
		newStorefrontRouter(h).ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String(), cacheapp.PageTags(ctx)
	}
	body, tags := render(shelfStub(2300, false, tax.DefaultDisplaySettings()))
	if !strings.Contains(body, `<strong class="product-card__price">61,49`) || !strings.Contains(body, `<span class="product-card__tax muted-note">incl. 23% VAT</span>`) {
		t.Fatalf("net store card:\n%s", body)
	}
	if !hasTag(tags, cacheapp.TaxDisplayTag()) {
		t.Fatalf("tags %v, want %s", tags, cacheapp.TaxDisplayTag())
	}
	body, _ = render(shelfStub(2300, true, tax.DisplaySettings{}))
	if !strings.Contains(body, `<strong class="product-card__price">49,99`) || strings.Contains(body, "product-card__tax") {
		t.Fatalf("inclusive store, rate off:\n%s", body)
	}
	body, tags = render(shelfTaxStub{})
	if !strings.Contains(body, `<strong class="product-card__price">49,99`) || strings.Contains(body, "product-card__tax") || hasTag(tags, cacheapp.TaxDisplayTag()) {
		t.Fatalf("not wired: tags %v\n%s", tags, body)
	}
}

func (s shelfTaxStub) Settings(context.Context, string) (pricingApp.ShelfTax, error) {
	return s.shelf, s.err
}
