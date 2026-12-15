package storefront_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// D13/D14 (PR-1332): product breadcrumb and placeholder, open detail
// sections, a summary that does not stretch, and numbered checkout steps.
func TestStorefrontProductCartCheckout_Layout(t *testing.T) {
	root := filepath.Join(repoThemesRoot(t), "default")
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	product := read("templates/product.html")
	crumbs := strings.Index(product, `<nav class="breadcrumbs" aria-label="{{ t "Breadcrumbs" }}">`)
	card := strings.Index(product, `<section class="product-detail-card">`)
	if crumbs < 0 || card < 0 || crumbs > card {
		t.Fatal("product breadcrumbs must sit above the product card")
	}
	css := read("static/css/style.css")
	for _, needle := range []string{
		"grid-template-columns: minmax(0, 7fr) minmax(0, 5fr);",
		".product-detail-card__body {\n    position: sticky;",
		".product-details__section {\n    padding: var(--space-6) 0;\n    background: none;\n    border: 0;",
		".product-specs {\n    grid-template-columns: repeat(2, minmax(0, 1fr));",
		".checkout-grid {\n    align-items: start;",
		".cart-summary,\n.checkout-summary-panel {\n    position: sticky;\n    top: var(--space-5);\n    align-content: start;",
		"counter-reset: checkout-step;",
		"content: counter(checkout-step);",
		".cart-row__remove button {\n    padding: 0;\n    border: 0;\n    background: none;",
	} {
		if !strings.Contains(css, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
}
