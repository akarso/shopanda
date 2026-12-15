package storefront_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type anchorMarkerSlots struct{ anchor string }

func (s anchorMarkerSlots) Render(anchor, placement string, _ interface{}) string {
	if anchor != s.anchor {
		return ""
	}
	return `<span data-slot="` + anchor + `:` + placement + `"></span>`
}

func detailsPage() storefront.StorefrontProductPageData {
	return storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{
			Product: &catalog.Product{ID: "p1", Name: "Wireless Mouse", Slug: "wireless-mouse", Description: "A quiet mouse."},
		},
		PriceText:  "PLN 49.99",
		Properties: []storefront.StorefrontProductProperty{{Label: "Brand", Value: "Northline"}},
	}
}

// PR-1333: the details sections live in _product_details.html inside the
// pdp.details slot, so plugins can add to them.
func TestStorefrontProduct_DetailsSlotRendersAroundSections(t *testing.T) {
	engine, err := themeapp.Load(filepath.Join(repoThemesRoot(t), "default"), theme.WithSlotSource(anchorMarkerSlots{anchor: "pdp.details"}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := engine.Render(&buf, "en", "product", detailsPage()); err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	order := []string{
		`data-slot="pdp.details:before"`,
		`<section class="product-details">`,
		`data-slot="pdp.details:prepend"`,
		`id="product-description-label"`,
		`id="product-specs-label"`,
		`id="product-reviews-label"`,
		`data-slot="pdp.details:append"`,
		`data-slot="pdp.details:after"`,
	}
	at := -1
	for _, needle := range order {
		i := strings.Index(body, needle)
		if i < 0 || i < at {
			t.Fatalf("%q missing or out of order (at %d, previous %d)", needle, i, at)
		}
		at = i
	}
}

// PR-1333: a child theme overrides only the details partial and keeps the
// rest of the default product page.
func TestStorefrontProduct_ChildThemeOverridesDetailsPartialOnly(t *testing.T) {
	themes := t.TempDir()
	copyTree(t, filepath.Join(repoThemesRoot(t), "default"), filepath.Join(themes, "default"))
	child := filepath.Join(themes, "tabs")
	if err := os.MkdirAll(filepath.Join(child, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(child, "theme.yaml"), "name: tabs\nversion: \"0.1.0\"\nparent: ../default\n")
	writeTestFile(t, filepath.Join(child, "templates", "_product_details.html"), `{{slot_container "pdp.details"}}
<section class="product-tabs" data-child-details>
    <div role="tablist"><button role="tab" aria-controls="tab-description">Description</button></div>
    <div role="tabpanel" id="tab-description"><p>{{ .Product.Description }}</p></div>
</section>
{{/slot_container}}
`)
	engine, err := themeapp.Load(child, theme.WithSlotSource(nil))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := engine.Render(&buf, "en", "product", detailsPage()); err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	for _, needle := range []string{`data-child-details`, `role="tablist"`, `A quiet mouse.`, `class="product-detail-card__price"`, `<header class="site-header">`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("child product page missing %q", needle)
		}
	}
	if strings.Contains(body, `id="product-specs-label"`) {
		t.Fatal("parent details sections should be replaced by the child partial")
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
