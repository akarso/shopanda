package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type similarStubSource struct {
	categories []string
	rows       []catalog.Product
}

func (s similarStubSource) ListCategoryIDsByProduct(context.Context, string) ([]string, error) {
	return s.categories, nil
}

func (s similarStubSource) FindByCategoryID(context.Context, string, int, int) ([]catalog.Product, error) {
	return s.rows, nil
}

type similarConfig map[string]interface{}

func (c similarConfig) Get(_ context.Context, key string) (interface{}, error) { return c[key], nil }

func similarPDP(t *testing.T, cfg similarConfig) (string, []string) {
	t.Helper()
	main := &catalog.Product{ID: "boot", Name: "Hiking Boot", Slug: "hiking-boot", Type: catalog.TypeSimple, Status: catalog.StatusActive,
		Attributes: map[string]interface{}{"brand": "acme"}}
	src := similarStubSource{categories: []string{"shoes"}, rows: []catalog.Product{
		*main,
		{ID: "sandal", Name: "Trail Sandal", Slug: "trail-sandal", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		{ID: "runner", Name: "Acme Runner", Slug: "acme-runner", Type: catalog.TypeSimple, Status: catalog.StatusActive,
			Attributes: map[string]interface{}{"brand": "acme"}},
	}}
	repo := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) { return main, nil }}
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), repo, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithSimilarProducts(catalogapp.NewSimilarProducts(src, cfg))
	req := httptest.NewRequest(http.MethodGet, "/products/hiking-boot", nil)
	ctx := cacheapp.ContextWithPageTagBag(req.Context())
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String(), cacheapp.PageTags(ctx)
}

func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func TestStorefrontProduct_SimilarProductsBlock(t *testing.T) {
	body, tags := similarPDP(t, similarConfig{})
	if !strings.Contains(body, `aria-labelledby="similar-products-title"`) {
		t.Fatalf("similar products block missing:\n%s", body)
	}
	runner := strings.Index(body, `href="/products/acme-runner"`)
	sandal := strings.Index(body, `href="/products/trail-sandal"`)
	if runner < 0 || sandal < 0 || runner > sandal {
		t.Fatalf("want Acme Runner (same brand) before Trail Sandal; runner=%d sandal=%d", runner, sandal)
	}
	if strings.Count(body, `href="/products/hiking-boot"`) != 0 {
		t.Fatal("product must not list itself")
	}
	for _, want := range []string{cacheapp.RecommendationsTag(), cacheapp.ProductTag("runner"), cacheapp.ProductTag("sandal"), cacheapp.ListingTag()} {
		if !hasTag(tags, want) {
			t.Fatalf("missing page tag %q in %v", want, tags)
		}
	}
}

func TestStorefrontProduct_SimilarProductsSwitchedOff(t *testing.T) {
	body, tags := similarPDP(t, similarConfig{catalogapp.ConfigKeySimilarProductsEnabled: false})
	if strings.Contains(body, "similar-products-title") {
		t.Fatalf("block must be absent when switched off:\n%s", body)
	}
	if !hasTag(tags, cacheapp.RecommendationsTag()) {
		t.Fatalf("page must carry %q so switching on purges it; tags %v", cacheapp.RecommendationsTag(), tags)
	}
	if hasTag(tags, cacheapp.ProductTag("runner")) {
		t.Fatalf("no candidate tags when off: %v", tags)
	}
}
