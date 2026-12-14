package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1978: both listing templates load the in-place filter script and mark
// the result summary it announces.
func TestStorefrontListing_InPlaceFilterHooks(t *testing.T) {
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		&mockStorefrontCategoryRepo{findAllFn: func(context.Context) ([]catalog.Category, error) {
			return []catalog.Category{{ID: "cat-1", Name: "Clothing", Slug: "clothing"}}, nil
		}},
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	)
	for _, path := range []string{"/products", "/categories", "/categories/clothing"} {
		rec := httptest.NewRecorder()
		newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, needle := range []string{"js/listing-filters.js", "data-listing-summary"} {
			if !strings.Contains(body, needle) {
				t.Errorf("%s missing %q", path, needle)
			}
		}
	}
}

func TestStorefrontListingFilters_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "listing_filters_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test listing_filters_test.js: %v\n%s", err, out)
	}
}
