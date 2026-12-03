package storefront_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type stubConfigurablePrices struct {
	amounts map[string]int64
	err     error
}

func (s stubConfigurablePrices) FindByVariantsCurrencyAndStore(_ context.Context, variantIDs []string, currency, _ string) (map[string]*pricing.Price, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := map[string]*pricing.Price{}
	for _, id := range variantIDs {
		amount, ok := s.amounts[id]
		if !ok {
			continue
		}
		price, err := pricing.NewPrice("price-"+id, id, "", shared.MustNewMoney(amount, currency))
		if err != nil {
			return nil, err
		}
		out[id] = &price
	}
	return out, nil
}

type stubStorefrontOptions struct {
	rows []catalog.ConfigurableOption
}

func (s stubStorefrontOptions) ListByProductID(context.Context, string) ([]catalog.ConfigurableOption, error) {
	if s.rows == nil {
		return []catalog.ConfigurableOption{}, nil
	}
	return s.rows, nil
}
func (stubStorefrontOptions) CountByProductID(context.Context, string) (int, error) { return 0, nil }
func (stubStorefrontOptions) Replace(context.Context, string, []catalog.ConfigurableOption) error {
	return nil
}

type stubStorefrontResolver struct {
	variantID string
	err       error
	bindings  []catalog.ConfigurableVariantBinding
	listErr   error
}

func (s stubStorefrontResolver) Resolve(context.Context, string, []catalog.ConfigurableSelection) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.variantID, nil
}

func (s stubStorefrontResolver) List(context.Context, string) ([]catalog.ConfigurableVariantBinding, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	if s.bindings != nil {
		return s.bindings, nil
	}
	return []catalog.ConfigurableVariantBinding{{
		Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
	}}, nil
}

func TestStorefrontHandler_ConfigurableProduct_RendersSelects(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Name: "Shirt", Slug: "shirt", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(context.Context, string, int, int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "v-red", ProductID: "cfg", SKU: "RED"}}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Label: "Color",
		Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}},
	}}}
	cartSvc, _, _ := newStorefrontCartService()
	unpriced := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), catalogPricePipeline(), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: []catalog.ConfigurableVariantBinding{{
			VariantID:  "v-red",
			Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
		}}})
	rec := httptest.NewRecorder()
	newStorefrontRouter(unpriced).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	if !strings.Contains(rec.Body.String(), "not for sale") || strings.Contains(rec.Body.String(), `name="config_color"`) || strings.Contains(rec.Body.String(), `class="omnibus"`) {
		t.Fatalf("unwired prices = %s", rec.Body.String())
	}

	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: []catalog.ConfigurableVariantBinding{{
			VariantID:  "v-red",
			Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
		}}}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000}})

	rec = httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="config_color"`) || !strings.Contains(body, `name="product_id" value="cfg"`) {
		t.Fatalf("body missing selects: %s", body)
	}
	if strings.Contains(body, `name="variant_id"`) {
		t.Fatalf("configurable form posted a hidden variant: %s", body)
	}
}

func TestStorefrontHandler_ConfigurableAdd_ResolvesVariant(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "cfg", SKU: "RED"}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}}
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("v-red", "EUR", 1000)
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000}})

	form := url.Values{"product_id": {"cfg"}, "config_color": {"red"}, "redirect_to": {"/products/shirt"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var cartID string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartID = cookie.Value
		}
	}
	cart, err := carts.FindByID(context.Background(), cartID)
	if err != nil || cart == nil || len(cart.Items) != 1 || cart.Items[0].VariantID != "v-red" {
		t.Fatalf("cart = %+v err=%v", cart, err)
	}

	bypass := url.Values{"variant_id": {"v-red"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(bypass.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "choose each option") {
		t.Fatalf("bypass = %d %s", rec.Code, rec.Body.String())
	}

	missing := stubStorefrontResolver{err: apperror.Validation("that combination is not available")}
	h = h.WithConfigurable(options, missing)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not available") {
		t.Fatalf("missing = %d %s", rec.Code, rec.Body.String())
	}

	mismatch := url.Values{"product_id": {"cfg"}, "config_color": {"red"}, "variant_id": {"v-other"}}
	h = h.WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(mismatch.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "does not match") {
		t.Fatalf("mismatch = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_ConfigurableProduct_HidesUnboundAndEmpty(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Name: "Shirt", Slug: "shirt", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(context.Context, string, int, int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "v-red", ProductID: "cfg", SKU: "RED"}}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Label: "Color",
		Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}},
	}}}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: []catalog.ConfigurableVariantBinding{{
			VariantID:  "v-red",
			Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
		}}}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000}})
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `value="red"`) || strings.Contains(body, `value="blue"`) {
		t.Fatalf("body = %s", body)
	}

	h = h.WithConfigurable(options, stubStorefrontResolver{bindings: []catalog.ConfigurableVariantBinding{}})
	rec = httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	body = rec.Body.String()
	if !strings.Contains(body, "not for sale") || strings.Contains(body, `name="config_color"`) || strings.Contains(body, `name="variant_id"`) {
		t.Fatalf("empty bindings body = %s", body)
	}
}

func TestStorefrontHandler_ConfigurableAdd_IgnoresStrayConfigFields(t *testing.T) {
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "simple", SKU: "SKU"}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}}
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1000)
	h := storefront.NewStorefrontHandler(createTestTheme(t), &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"})

	form := url.Values{"variant_id": {"var-1"}, "config_color": {"red"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var cartID string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartID = cookie.Value
		}
	}
	cart, err := carts.FindByID(context.Background(), cartID)
	if err != nil || cart == nil || len(cart.Items) != 1 || cart.Items[0].VariantID != "var-1" {
		t.Fatalf("cart = %+v err=%v", cart, err)
	}
}

func TestStorefrontHandler_ConfigurableJSONAdd_RefusesBareVariant(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "cfg", SKU: "RED"}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}}
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("v-red", "EUR", 1000)
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"})
	token, cookies := storefrontCSRFToken(t, h)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/storefront/cart/items", strings.NewReader(`{"variant_id":"v-red"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpshared.CSRFHeaderName, token)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "choose each option") {
		t.Fatalf("json = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_ConfigurableAdd_LookupFailure(t *testing.T) {
	variants := &mockStorefrontVariantRepo{findByIDFn: func(context.Context, string) (*catalog.Variant, error) {
		return nil, errors.New("db down")
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"})
	form := url.Values{"variant_id": {"v-red"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("lookup = %d %s", rec.Code, rec.Body.String())
	}

	variants.findByIDFn = func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "missing"}, nil
	}
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return nil, nil
	}}
	h = storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("nil product = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_ConfigurableProduct_RendersCombinationsAndPrice(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Name: "Shirt", Slug: "shirt", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(context.Context, string, int, int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "v-red", ProductID: "cfg"}}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}}},
		{Code: "size", Label: "Size", Values: []catalog.ConfigurableOptionValue{{Code: "s", Label: "S"}, {Code: "m", Label: "M"}}},
	}}
	bindings := []catalog.ConfigurableVariantBinding{
		{VariantID: "v-red", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}, {OptionCode: "size", ValueCode: "s"}}},
		{VariantID: "v-blue", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "blue"}, {OptionCode: "size", ValueCode: "m"}}},
	}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), catalogPricePipeline(), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: bindings}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000, "v-blue": 2500}})
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `name="combination"`) || !strings.Contains(body, `value="color=red|size=s"`) || !strings.Contains(body, "Red / S") || !strings.Contains(body, "Blue / M") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, `name="config_color"`) || strings.Contains(body, "color=red|size=m") {
		t.Fatalf("unbound combination was offered: %s", body)
	}
	if strings.Count(body, "From EUR 10.00 to EUR 25.00") != 1 || !strings.Contains(body, `class="omnibus">0.50|From EUR 10.00 to EUR 25.00|reference offer`) {
		t.Fatalf("price = %s", body)
	}
	if strings.Contains(body, "has-offer") {
		t.Fatalf("range published a single offer: %s", body)
	}
}

func TestStorefrontHandler_ConfigurableProduct_OmnibusUsesPricedBindings(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Name: "Shirt", Slug: "shirt", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(context.Context, string, int, int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "v-red", ProductID: "cfg"}}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}}},
		{Code: "size", Label: "Size", Values: []catalog.ConfigurableOptionValue{{Code: "s", Label: "S"}, {Code: "m", Label: "M"}}},
	}}
	bindings := []catalog.ConfigurableVariantBinding{
		{VariantID: "v-red", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}, {OptionCode: "size", ValueCode: "s"}}},
		{VariantID: "v-blue", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "blue"}, {OptionCode: "size", ValueCode: "m"}}},
	}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), catalogPricePipeline(), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: bindings}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000, "v-blue": 2500}}).
		WithConfigurablePriceHistory(stubConfigurableHistory{lowest: map[string]int64{"v-red": 1000, "v-blue": 700}})
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `class="omnibus">7.00|From EUR 10.00 to EUR 25.00`) || strings.Contains(body, "reference offer") || strings.Contains(body, ">0.50|") {
		t.Fatalf("omnibus = %s", body)
	}
	if strings.Count(body, "From EUR 10.00 to EUR 25.00") != 1 {
		t.Fatalf("from/to count in %s", body)
	}
}

type stubConfigurableHistory struct {
	lowest map[string]int64
}

func (s stubConfigurableHistory) LowestSinceByVariants(_ context.Context, variantIDs []string, currency, _ string, _ time.Time) (map[string]*pricing.PriceSnapshot, error) {
	out := map[string]*pricing.PriceSnapshot{}
	for _, id := range variantIDs {
		amount, ok := s.lowest[id]
		if !ok {
			continue
		}
		snap, err := pricing.NewPriceSnapshot("snap-"+id, id, "", shared.MustNewMoney(amount, currency))
		if err != nil {
			return nil, err
		}
		copied := snap
		out[id] = &copied
	}
	return out, nil
}

func TestStorefrontHandler_ConfigurableAdd_Combination(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{
		{Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}, {Code: "blue"}}},
		{Code: "size", Values: []catalog.ConfigurableOptionValue{{Code: "s"}, {Code: "m"}}},
	}}
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("v-red", "EUR", 1000)
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(&mockStorefrontVariantRepo{}, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-red"}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000}})
	form := url.Values{"product_id": {"cfg"}, "combination": {"color=red|size=s"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var cartID string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartID = cookie.Value
		}
	}
	cart, err := carts.FindByID(context.Background(), cartID)
	if err != nil || cart == nil || len(cart.Items) != 1 || cart.Items[0].VariantID != "v-red" {
		t.Fatalf("cart = %+v err=%v", cart, err)
	}
}

func TestStorefrontHandler_ConfigurableAdd_UnpricedCombination(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}, {Code: "blue"}},
	}}}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(&mockStorefrontVariantRepo{}, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{variantID: "v-blue"}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000}})
	form := url.Values{"product_id": {"cfg"}, "config_color": {"blue"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not available") {
		t.Fatalf("unpriced = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_ConfigurableAdd_UnwiredOptions(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findByIDFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "cfg"}, nil
	}}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc)
	form := url.Values{"variant_id": {"v-red"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("unwired = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_ConfigurableProduct_OmitsUnpricedAndFailedPrices(t *testing.T) {
	product := &catalog.Product{ID: "cfg", Name: "Shirt", Slug: "shirt", Type: catalog.TypeConfigurable, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) {
		return product, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(context.Context, string, int, int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "v-red", ProductID: "cfg"}}, nil
	}}
	options := stubStorefrontOptions{rows: []catalog.ConfigurableOption{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}}},
		{Code: "size", Label: "Size", Values: []catalog.ConfigurableOptionValue{{Code: "s", Label: "S"}, {Code: "m", Label: "M"}}},
	}}
	bindings := []catalog.ConfigurableVariantBinding{
		{VariantID: "v-red", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}, {OptionCode: "size", ValueCode: "s"}}},
		{VariantID: "v-blue", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "blue"}, {OptionCode: "size", ValueCode: "m"}}},
	}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), catalogPricePipeline(), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: bindings}).
		WithConfigurablePrices(stubConfigurablePrices{amounts: map[string]int64{"v-red": 1000}})
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `value="color=red|size=s"`) || strings.Contains(body, "Blue / M") || strings.Contains(body, "color=blue|size=m") {
		t.Fatalf("unpriced binding stayed on the page: %s", body)
	}
	if !strings.Contains(body, "EUR 10.00") || strings.Contains(body, "From EUR") {
		t.Fatalf("price = %s", body)
	}

	h = storefront.NewStorefrontHandler(createTestTheme(t), repo, newStorefrontCategoryMock(), catalogPricePipeline(), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithConfigurable(options, stubStorefrontResolver{bindings: bindings}).
		WithConfigurablePrices(stubConfigurablePrices{err: errors.New("prices down")})
	rec = httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/shirt", nil))
	body = rec.Body.String()
	if !strings.Contains(body, "not for sale") || strings.Contains(body, `name="combination"`) || strings.Contains(body, `class="omnibus"`) || strings.Contains(body, "has-offer") {
		t.Fatalf("failed price load = %s", body)
	}
}

type catalogPriceBlock struct{}

func (catalogPriceBlock) Name() string { return "catalog_price" }

func (catalogPriceBlock) Apply(ctx *composition.ProductContext) error {
	amount := int64(100)
	if ctx.Meta == nil {
		ctx.Meta = map[string]interface{}{}
	}
	ctx.Meta[composition.MetaOffer] = composition.PublicOffer{Amount: &amount, Currency: "EUR", VariantID: "v-first"}
	ctx.Blocks = append(ctx.Blocks, composition.Block{
		Type: "price_indication",
		Data: map[string]interface{}{
			"current_price":    "1.00",
			"lowest_30d_price": "0.50",
			"currency":         "EUR",
		},
	}, composition.Block{
		Type: "jsonld",
		Data: map[string]interface{}{
			"jsonld": map[string]interface{}{
				"offers": map[string]interface{}{"price": "1.00"},
			},
		},
	})
	return nil
}

func catalogPricePipeline() *composition.Pipeline[composition.ProductContext] {
	pipe := composition.NewPipeline[composition.ProductContext]()
	pipe.AddStep(catalogPriceBlock{})
	return pipe
}
