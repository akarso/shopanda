package storefront_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type multiAnchorSlots map[string]bool

func (s multiAnchorSlots) Render(anchor, placement string, _ interface{}) string {
	if !s[anchor] {
		return ""
	}
	return `<span data-slot="` + anchor + `:` + placement + `"></span>`
}

// PR-1335: shared listing partials, plp.filters and plp.results slots, and the
// range filter script as a static file.
func TestStorefrontListing_PartialsSlotsAndRangeScript(t *testing.T) {
	root := filepath.Join(repoThemesRoot(t), "default")
	for _, name := range []string{"product_list.html", "category.html"} {
		b, err := os.ReadFile(filepath.Join(root, "templates", name))
		if err != nil {
			t.Fatal(err)
		}
		tpl := string(b)
		for _, needle := range []string{
			`{{ template "_listing_toolbar.html" . }}`,
			`{{ template "_pagination.html" . }}`,
			`{{slot_container "plp.results"}}`,
		} {
			if !strings.Contains(tpl, needle) {
				t.Fatalf("%s missing %q", name, needle)
			}
		}
		if strings.Contains(tpl, `class="pagination"`) || strings.Contains(tpl, `class="listing-sort"`) {
			t.Fatalf("%s still carries its own toolbar or pagination copy", name)
		}
	}

	engine, err := themeapp.Load(root, theme.WithSlotSource(multiAnchorSlots{"plp.filters": true, "plp.results": true}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	page := storefront.StorefrontListingPageData{
		Title:      "All Products",
		View:       "grid",
		Products:   []storefront.StorefrontProductCard{{Name: "Mouse", Slug: "mouse"}},
		Filters:    []storefront.StorefrontFilterGroup{{Name: "Color", Values: []storefront.StorefrontFilterValue{{Label: "Red", URL: "/products?attr_color=red", Count: 1}}}},
		Pagination: storefront.StorefrontPaginationData{TotalPages: 1, Links: []storefront.StorefrontPaginationLink{{Label: "1", URL: "/products", Current: true}}},
	}
	if err := engine.Render(&buf, "en", "product_list", page); err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	order := []string{
		`data-slot="plp.filters:before"`,
		`<aside class="listing-filters"`,
		`data-slot="plp.filters:prepend"`,
		`Red`,
		`data-slot="plp.filters:append"`,
		`data-slot="plp.filters:after"`,
		`data-slot="plp.results:before"`,
		`<div class="listing-results">`,
		`data-slot="plp.results:prepend"`,
		`href="/products/mouse"`,
		`class="pagination"`,
		`data-slot="plp.results:append"`,
		`data-slot="plp.results:after"`,
	}
	at := -1
	for _, needle := range order {
		i := strings.Index(body, needle)
		if i < 0 || i < at {
			t.Fatalf("%q missing or out of order (at %d, previous %d)", needle, i, at)
		}
		at = i
	}
	if !strings.Contains(body, `<script src="/static/js/range-filter.js`) {
		t.Fatal("filter column must load js/range-filter.js")
	}
	filters, err := os.ReadFile(filepath.Join(root, "templates", "_listing_filters.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(filters), "querySelectorAll(\"[data-range-filter]\")") {
		t.Fatal("range filter logic must live in static/js/range-filter.js")
	}
}
