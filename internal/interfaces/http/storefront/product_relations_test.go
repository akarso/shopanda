package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	cartApp "github.com/akarso/shopanda/internal/application/cart"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type relationStubRepo map[catalog.RelationKind]map[string][]string

func (m relationStubRepo) ListRelated(_ context.Context, id string, kind catalog.RelationKind) ([]string, error) {
	return m[kind][id], nil
}

func (m relationStubRepo) ListRelatedForProducts(_ context.Context, ids []string, kind catalog.RelationKind) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range ids {
		if rows := m[kind][id]; len(rows) > 0 {
			out[id] = rows
		}
	}
	return out, nil
}

func (m relationStubRepo) ReplaceRelated(context.Context, string, catalog.RelationKind, []string) error {
	return nil
}

type relationStubProducts map[string]*catalog.Product

func (m relationStubProducts) ListByIDs(_ context.Context, ids []string) (map[string]*catalog.Product, error) {
	out := map[string]*catalog.Product{}
	for _, id := range ids {
		if p, ok := m[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func relationFixtures(cfg similarConfig) *catalogapp.ProductRelations {
	repo := relationStubRepo{
		catalog.RelationUpsell:    {"boot": {"pro-boot"}},
		catalog.RelationCrossSell: {"p1": {"socks", "p1-other"}},
	}
	products := relationStubProducts{
		"pro-boot": {ID: "pro-boot", Name: "Pro Boot", Slug: "pro-boot", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		"socks":    {ID: "socks", Name: "Wool Socks", Slug: "wool-socks", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		"p1-other": {ID: "p1-other", Name: "Shoe Polish", Slug: "shoe-polish", Type: catalog.TypeSimple, Status: catalog.StatusActive},
	}
	return catalogapp.NewProductRelations(repo, products, cfg)
}

func upsellPDP(t *testing.T, cfg similarConfig) (string, []string) {
	t.Helper()
	main := &catalog.Product{ID: "boot", Name: "Hiking Boot", Slug: "hiking-boot", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) { return main, nil }}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithProductRelations(relationFixtures(cfg))
	req := httptest.NewRequest(http.MethodGet, "/products/hiking-boot", nil)
	ctx := cacheapp.ContextWithPageTagBag(req.Context())
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String(), cacheapp.PageTags(ctx)
}

func TestStorefrontProduct_UpsellBlock(t *testing.T) {
	body, tags := upsellPDP(t, similarConfig{})
	if !strings.Contains(body, `id="upsell-products-title"`) || !strings.Contains(body, `href="/products/pro-boot"`) {
		t.Fatalf("upsell block missing:\n%s", body)
	}
	if !hasTag(tags, cacheapp.ProductTag("pro-boot")) || !hasTag(tags, cacheapp.RecommendationsTag()) {
		t.Fatalf("tags %v", tags)
	}
	body, tags = upsellPDP(t, similarConfig{catalogapp.ConfigKeyUpsellEnabled: false})
	if strings.Contains(body, "upsell-products-title") {
		t.Fatal("upsell block must be absent when switched off")
	}
	if !hasTag(tags, cacheapp.RecommendationsTag()) {
		t.Fatalf("switched-off page must still carry %q", cacheapp.RecommendationsTag())
	}
}

func cartPageWithCrossSells(t *testing.T, cfg similarConfig) string {
	t.Helper()
	repo := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		return &catalog.Product{ID: id, Name: "Trail Shoe", Slug: "trail-shoe"}, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "p1", SKU: "SHOE-42", Name: "Size 42"}, nil
	}}
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	currentCart, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cartSvc.AddItem(context.Background(), currentCart.ID, "", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatal(err)
	}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithProductRelations(relationFixtures(cfg))
	req := httptest.NewRequest(http.MethodGet, "/cart", nil)
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: currentCart.ID})
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestStorefrontCart_CrossSellBlock(t *testing.T) {
	body := cartPageWithCrossSells(t, similarConfig{})
	socks := strings.Index(body, `href="/products/wool-socks"`)
	polish := strings.Index(body, `href="/products/shoe-polish"`)
	if !strings.Contains(body, `id="cross-sell-products-title"`) || socks < 0 || polish < socks {
		t.Fatalf("cross-sell block missing or out of order:\n%s", body)
	}
	if strings.Contains(body, `id="cross-sell-products-title"`) && strings.Index(body, `id="cross-sell-products-title"`) < strings.Index(body, `class="cart-table"`) {
		t.Fatal("cross-sells belong after the cart lines")
	}
	body = cartPageWithCrossSells(t, similarConfig{catalogapp.ConfigKeyCrossSellEnabled: false})
	if strings.Contains(body, "cross-sell-products-title") {
		t.Fatal("cross-sell block must be absent when switched off")
	}
}
