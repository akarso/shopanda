package storefront_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontListing_HomeDropsProofCopy(t *testing.T) {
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
	st := testStore(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, gone := range []string{"What shipped in PR-224", "Bundled CSS pipeline", "BASE STOREFRONT THEME", "Ready for listing pages"} {
		if strings.Contains(body, gone) {
			t.Fatalf("home still has implementer copy %q", gone)
		}
	}
	for _, needle := range []string{`href="/products"`, "Browse products", `href="/categories/clothing"`, `id="home-categories-label"`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("home missing %q", needle)
		}
	}
}

func TestStorefrontListing_ProductCard(t *testing.T) {
	searchEngine := &mockSearchEngine{searchFn: func(context.Context, search.SearchQuery) (search.SearchResult, error) {
		return search.SearchResult{
			Products: []search.Product{
				{
					ID: "p1", Name: "Wireless Mouse", Slug: "wireless-mouse",
					Description: "A quiet mouse for the desk.", Price: 4999, InStock: true,
					Status: "active", Type: "simple",
				},
				{
					ID: "p2", Name: "Empty Shelf", Slug: "empty-shelf",
					Price: 1000, InStock: false, Status: "active", Type: "simple",
				},
			},
			Total: 2,
		}, nil
	}}
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		searchEngine,
	)
	st := testStore(t)
	req := httptest.NewRequest(http.MethodGet, "/products", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, needle := range []string{
		`class="product-card"`,
		`href="/products/wireless-mouse"`,
		"Wireless Mouse",
		"49,99\u00a0zł", // PR-2202: pl/PL store format
		`product-card__badge--in`,
		"In stock",
		`product-card__badge--out`,
		"Out of stock",
		`aria-label="View mode"`,
		`aria-label="Sort products"`,
		">Grid<",
		">List<",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("listing missing %q", needle)
		}
	}
	if strings.Contains(body, "View product") || strings.Contains(body, `class="eyebrow">Product<`) || strings.Contains(body, "A quiet mouse") {
		t.Fatal("product card still repeats a view button, a Product eyebrow, or the description")
	}
	css, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	cssText := string(css)
	for _, needle := range []string{`aspect-ratio: 4 / 5`, `repeat(2, minmax(0, 1fr))`, `.product-card__badge--in`} {
		if !strings.Contains(cssText, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
	narrow := cssText[strings.LastIndex(cssText, "@media (max-width: 640px)"):]
	if strings.Contains(narrow, "listing-toolbar__group") {
		t.Fatal("narrow layout must not stack listing toolbar groups into full-width controls")
	}
	gridAt := strings.Index(cssText, ".site-header__bar,")
	gridEnd := strings.Index(cssText[gridAt:], "display: grid;")
	if gridAt < 0 || gridEnd < 0 || strings.Contains(cssText[gridAt:gridAt+gridEnd], ".listing-toolbar") {
		t.Fatal("listing toolbar must not share the grid display rule")
	}
	flexAt := strings.Index(cssText, ".listing-toolbar {")
	if flexAt < 0 || !strings.Contains(cssText[flexAt:flexAt+180], "display: flex;") {
		t.Fatal("listing toolbar display must be flex")
	}
}

func TestStorefrontListing_CarouselOmitsEmptyPrice(t *testing.T) {
	var buf bytes.Buffer
	err := loadDefaultTheme(t).Render(&buf, "en", "home", storefront.StorefrontHomePageData{
		Blocks: []storefront.StorefrontContentBlock{{
			Type:          "product_carousel",
			CarouselTitle: "Featured",
			Products: []storefront.StorefrontProductCard{{
				Name:     "Headphones",
				Slug:     "headphones",
				TitleTag: "h3",
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	if strings.Contains(body, "Check price") {
		t.Fatalf("carousel card invented a price:\n%s", body)
	}
	if !strings.Contains(body, "<h3><a href=\"/products/headphones\">Headphones</a></h3>") {
		t.Fatalf("carousel card heading:\n%s", body)
	}
}

func TestStorefrontListing_EmptyCategoryKeepsToolbar(t *testing.T) {
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		&mockStorefrontCategoryRepo{findAllFn: func(context.Context) ([]catalog.Category, error) {
			return []catalog.Category{{ID: "cat-e", Name: "Electronics", Slug: "electronics"}}, nil
		}},
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	)
	st := testStore(t)
	req := httptest.NewRequest(http.MethodGet, "/categories/electronics", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, needle := range []string{`aria-label="View mode"`, `aria-label="Sort products"`, "Nothing to show", ">Grid<", ">Newest<"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("empty category missing %q", needle)
		}
	}
}

// D13/D14 (PR-1331): borderless card with an icon placeholder, a filter
// column behind a disclosure, a sort menu, and breadcrumbs above the title.
func TestStorefrontListing_FilterColumnSortMenuAndPlaceholder(t *testing.T) {
	root := filepath.Join(repoThemesRoot(t), "default", "templates")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	card := read("_product_card.html")
	if !strings.Contains(card, `<span class="product-card__placeholder"><svg aria-hidden="true"`) || !strings.Contains(card, `<span class="sr-only">{{ .Name }}</span>`) {
		t.Fatal("card placeholder must be an icon with the name kept for screen readers")
	}
	filters := read("_listing_filters.html")
	for _, needle := range []string{
		`<details class="listing-filters-disclosure" open>`,
		`<details class="facet-group"{{ if $open }} open{{ end }}>`,
		`{{ $open := or .Range (lt $i 3) }}`,
	} {
		if !strings.Contains(filters, needle) {
			t.Fatalf("_listing_filters.html missing %q", needle)
		}
	}
	if !strings.Contains(read("_listing_toolbar.html"), `<details class="listing-sort">`) {
		t.Fatal("_listing_toolbar.html missing the sort menu")
	}
	for _, name := range []string{"product_list.html", "category.html"} {
		tpl := read(name)
		for _, needle := range []string{
			`{{ template "_listing_toolbar.html" . }}`,
			`<div class="listing-layout{{ if .Filters }} listing-layout--filters{{ end }}">`,
			`<div class="listing-results">`,
		} {
			if !strings.Contains(tpl, needle) {
				t.Fatalf("%s missing %q", name, needle)
			}
		}
	}
	category := read("category.html")
	if strings.Index(category, `{{ template "_breadcrumbs.html" . }}`) > strings.Index(category, `class="page-intro listing-intro"`) {
		t.Fatal("category breadcrumbs must sit above the title")
	}
	css, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	cssText := string(css)
	for _, needle := range []string{
		"grid-template-columns: 15rem minmax(0, 1fr);",
		".listing-filters-disclosure::details-content {",
		".product-card {\n    gap: var(--space-3);\n    overflow: visible;\n    background: none;\n    border: 0;",
		".home-categories a.home-categories__tile {",
	} {
		if !strings.Contains(cssText, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
	script, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "js", "nav-disclosure.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), `".listing-filters-disclosure"`) || !strings.Contains(string(script), `min-width: 900px`) {
		t.Fatal("disclosure script must close the filter panel under 900px")
	}
}
