package storefront_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontProduct_DefaultThemeProduct(t *testing.T) {
	t.Run("simple in stock", func(t *testing.T) {
		body := getDefaultProduct(t, defaultProductCase{
			product: &catalog.Product{
				ID: "mouse", Name: "Wireless Mouse", Slug: "wireless-mouse",
				Type: catalog.TypeSimple, Status: catalog.StatusActive,
				Attributes: map[string]any{"image_url": "/media/mouse.jpg"},
			},
			variants: []catalog.Variant{{ID: "v-mouse", ProductID: "mouse"}},
			pipe:     pricedStockPipeline(4999, "PLN", true),
		})
		assertBuyBoxAgrees(t, body, "PLN 49.99")
		if !strings.Contains(body, `product-card__badge--in`) || !strings.Contains(body, `src="/media/mouse.jpg"`) || strings.Contains(body, `disabled>Add to cart</button>`) {
			t.Fatalf("simple product:\n%s", body)
		}
	})

	t.Run("ranged configurable", func(t *testing.T) {
		pipe := catalogPricePipeline()
		pipe.AddStep(offerInStockStep{})
		body := getDefaultProduct(t, defaultProductCase{
			product: &catalog.Product{
				ID: "shirt", Name: "Shirt", Slug: "shirt",
				Type: catalog.TypeConfigurable, Status: catalog.StatusActive,
			},
			variants: []catalog.Variant{{ID: "v-red", ProductID: "shirt"}, {ID: "v-blue", ProductID: "shirt"}},
			pipe:     pipe,
			options: stubStorefrontOptions{rows: []catalog.ConfigurableOption{
				{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}}},
				{Code: "size", Label: "Size", Values: []catalog.ConfigurableOptionValue{{Code: "s", Label: "S"}, {Code: "m", Label: "M"}}},
			}},
			bindings: []catalog.ConfigurableVariantBinding{
				{VariantID: "v-red", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}, {OptionCode: "size", ValueCode: "s"}}},
				{VariantID: "v-blue", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "blue"}, {OptionCode: "size", ValueCode: "m"}}},
			},
			prices: map[string]int64{"v-red": 1000, "v-blue": 2500},
		})
		assertBuyBoxAgrees(t, body, "From EUR 10.00 to EUR 25.00")
		if strings.Contains(body, "current price: EUR 1.00") || strings.Contains(body, `disabled>Add to cart</button>`) || !strings.Contains(body, `name="combination"`) {
			t.Fatalf("ranged configurable:\n%s", body)
		}
		if strings.Count(body, "From EUR 10.00 to EUR 25.00") != 2 {
			t.Fatalf("range price count = %d, want buy box and omnibus", strings.Count(body, "From EUR 10.00 to EUR 25.00"))
		}
	})

	t.Run("unavailable", func(t *testing.T) {
		body := getDefaultProduct(t, defaultProductCase{
			product: &catalog.Product{
				ID: "kit", Name: "Empty Kit", Slug: "empty-kit",
				Type: catalog.TypeConfigurable, Status: catalog.StatusActive,
			},
			variants: []catalog.Variant{{ID: "v-kit", ProductID: "kit"}},
			pipe:     catalogPricePipeline(),
			options: stubStorefrontOptions{rows: []catalog.ConfigurableOption{{
				Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}},
			}}},
			bindings: []catalog.ConfigurableVariantBinding{{
				VariantID: "v-kit", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
			}},
			priceErr: errors.New("prices down"),
		})
		if !strings.Contains(body, "This product is not for sale.") || strings.Contains(body, ">Add to cart</button>") || strings.Contains(body, `class="product-detail-card__media">`) || strings.Contains(body, "product-detail-card__price") {
			t.Fatalf("unavailable product:\n%s", body)
		}
	})

	t.Run("out of stock", func(t *testing.T) {
		body := getDefaultProduct(t, defaultProductCase{
			product: &catalog.Product{
				ID: "shelf", Name: "Empty Shelf", Slug: "empty-shelf",
				Type: catalog.TypeSimple, Status: catalog.StatusActive,
			},
			variants: []catalog.Variant{{ID: "v-shelf", ProductID: "shelf"}},
			pipe:     pricedStockPipeline(1000, "PLN", false),
		})
		assertBuyBoxAgrees(t, body, "PLN 10.00")
		if !strings.Contains(body, `product-card__badge--out`) || !strings.Contains(body, `data-out-of-stock="1"`) || !strings.Contains(body, `disabled>Add to cart</button>`) {
			t.Fatalf("out of stock product:\n%s", body)
		}
	})
}

type defaultProductCase struct {
	product  *catalog.Product
	variants []catalog.Variant
	pipe     *composition.Pipeline[composition.ProductContext]
	options  stubStorefrontOptions
	bindings []catalog.ConfigurableVariantBinding
	prices   map[string]int64
	priceErr error
}

func getDefaultProduct(t *testing.T, c defaultProductCase) string {
	t.Helper()
	rec := httptest.NewRecorder()
	defaultProductHandler(t, c).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/"+c.product.Slug, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func defaultProductHandler(t *testing.T, c defaultProductCase) http.Handler {
	t.Helper()
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) {
		return c.product, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(context.Context, string, int, int) ([]catalog.Variant, error) {
		return c.variants, nil
	}}
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), c.pipe, composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc)
	if c.product.Type == catalog.TypeConfigurable {
		prices := stubConfigurablePrices{amounts: c.prices, err: c.priceErr}
		h = h.WithConfigurable(c.options, stubStorefrontResolver{bindings: c.bindings}).WithConfigurablePrices(prices)
	}
	return newStorefrontRouter(h)
}

func assertBuyBoxAgrees(t *testing.T, body, price string) {
	t.Helper()
	if !strings.Contains(body, `class="product-detail-card__price">`+price+`</p>`) {
		t.Fatalf("buy box missing %q", price)
	}
	if !strings.Contains(body, "current price: "+price) {
		t.Fatalf("omnibus current price disagrees with %q", price)
	}
}

type pricedStockStep struct {
	amount   int64
	currency string
	inStock  bool
}

func (s pricedStockStep) Name() string { return "priced_stock" }

func (s pricedStockStep) Apply(ctx *composition.ProductContext) error {
	if ctx.Meta == nil {
		ctx.Meta = map[string]interface{}{}
	}
	amount := s.amount
	ctx.Meta[composition.MetaOffer] = composition.PublicOffer{
		Amount: &amount, Currency: s.currency, InStock: s.inStock, VariantID: "v1",
	}
	major := fmt.Sprintf("%.2f", float64(s.amount)/100)
	ctx.Blocks = append(ctx.Blocks, composition.Block{
		Type: "price_indication",
		Data: map[string]interface{}{
			"current_price":    major,
			"lowest_30d_price": major,
			"currency":         s.currency,
		},
	})
	return nil
}

func pricedStockPipeline(amount int64, currency string, inStock bool) *composition.Pipeline[composition.ProductContext] {
	pipe := composition.NewPipeline[composition.ProductContext]()
	pipe.AddStep(pricedStockStep{amount: amount, currency: currency, inStock: inStock})
	return pipe
}

type offerInStockStep struct{}

func (offerInStockStep) Name() string { return "offer_in_stock" }

func (offerInStockStep) Apply(ctx *composition.ProductContext) error {
	offer, ok := composition.OfferFromMeta(ctx.Meta)
	if !ok {
		return nil
	}
	offer.InStock = true
	ctx.Meta[composition.MetaOffer] = offer
	return nil
}
