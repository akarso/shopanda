package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontHeader_Disclosure(t *testing.T) {
	body := renderThemeHome(t, loadDefaultTheme(t))
	for _, needle := range []string{
		`<details class="site-nav-disclosure" open>`,
		`class="site-nav-disclosure__summary"`,
		`<span class="sr-only">Menu</span></summary>`,
		`icons.svg?v=`,
		`#menu`,
		`<nav class="site-nav" aria-label="Primary">`,
		`<nav class="site-footer__links" aria-label="Footer shortcuts">`,
		`<a class="account-pill"`,
		`<a class="cart-pill"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("home missing %q", needle)
		}
	}
	if strings.Contains(body, "Sign in to view orders and profile.") {
		t.Fatal("signed-out header must not stack the sign-in note under Account")
	}
	if strings.Contains(body, `<details class="account-widget">`) {
		t.Fatal("signed-out account stays a link")
	}
	nav := disclosureChunk(t, body)
	for _, needle := range []string{`aria-label="Primary"`, `href="/"`, `href="/products"`} {
		if !strings.Contains(nav, needle) {
			t.Fatalf("disclosure missing %q:\n%s", needle, nav)
		}
	}
	if !strings.Contains(body, "nav-disclosure.js") {
		t.Fatal("home missing the disclosure script")
	}
	css, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	cssText := string(css)
	for _, needle := range []string{
		`.site-nav-disclosure::details-content`,
		`content-visibility: visible`,
		`summary:focus-visible`,
		`.cart-widget__details > .mini-cart-shell`,
		`.account-widget > .account-widget__panel`,
		`@media (min-width: 641px), print`,
	} {
		if !strings.Contains(cssText, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
	script, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "js", "nav-disclosure.js"))
	if err != nil {
		t.Fatal(err)
	}
	scriptText := string(script)
	for _, needle := range []string{`min-width: 641px`, `setAttribute("open"`, `cart-updated`, `key !== "Escape"`, `!details.open`} {
		if !strings.Contains(scriptText, needle) {
			t.Fatalf("disclosure script missing %q", needle)
		}
	}
	layout, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "templates", "layout.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(layout), "ShellScriptURL") {
		t.Fatal("layout.html must load the disclosure script so a header override keeps it")
	}
	header, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "templates", "_header.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(header), "ShellScriptURL") {
		t.Fatal("disclosure script belongs in layout.html, not _header.html")
	}
	license, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "icons-LICENSE.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(license), "ISC") || !strings.Contains(string(license), "Lucide") {
		t.Fatal("storefront icon sprite must keep the Lucide license")
	}
	icons, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "icons.svg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"menu", "search", "shopping-bag", "user", "chevron-down", "moon", "sun"} {
		if !strings.Contains(string(icons), `id="`+id+`"`) {
			t.Fatalf("storefront sprite missing %s", id)
		}
	}
	if strings.Count(string(icons), "<symbol ") != 7 {
		t.Fatal("storefront sprite should hold the seven header symbols only")
	}
}

func TestStorefrontHeader_SignedInCartDisclosure(t *testing.T) {
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		&mockStorefrontCategoryRepo{findAllFn: func(context.Context) ([]catalog.Category, error) {
			return []catalog.Category{{ID: "cat-1", Name: "Clothing", Slug: "clothing"}}, nil
		}},
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithCart(nil, cartSvc)
	st := testStore(t)
	req := storefrontCustomerRequest(httptest.NewRequest(http.MethodGet, "/", nil), "cust-1")
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, needle := range []string{
		`<details class="account-widget">`,
		`<a class="cart-pill" href="/cart">`,
		`<details class="cart-widget__details">`,
		`aria-label="Open mini-cart"`,
		`<span class="sr-only">Cart preview</span></summary>`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("signed-in home missing %q", needle)
		}
	}
	nav := disclosureChunk(t, body)
	if !strings.Contains(nav, `class="site-nav"`) {
		t.Fatalf("disclosure missing primary nav:\n%s", nav)
	}
	for _, needle := range []string{`id="site-category-nav-label"`, `href="/categories/clothing"`} {
		if strings.Contains(nav, needle) {
			t.Fatalf("header lists every category beside the menu (%q):\n%s", needle, nav)
		}
	}
	tag := miniCartTag(t, body)
	if !strings.Contains(tag, `hx-trigger="intersect"`) || strings.Contains(tag, "once") {
		t.Fatalf("mini-cart must refetch whenever it is shown: %s", tag)
	}
	if strings.Contains(tag, "load") || strings.Contains(tag, "cart-updated") {
		t.Fatalf("closed mini-cart must not listen for load or cart-updated: %s", tag)
	}
}

func miniCartTag(t *testing.T, body string) string {
	t.Helper()
	idx := strings.Index(body, `class="mini-cart-shell"`)
	if idx < 0 {
		t.Fatal("missing mini-cart shell")
	}
	start := strings.LastIndex(body[:idx], "<")
	end := strings.Index(body[idx:], ">")
	if start < 0 || end < 0 {
		t.Fatal("mini-cart shell tag is incomplete")
	}
	return body[start : idx+end]
}

func disclosureChunk(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `class="site-nav-disclosure"`)
	if start < 0 {
		t.Fatal("missing site-nav-disclosure")
	}
	end := strings.Index(body[start:], "</details>")
	if end < 0 {
		t.Fatal("disclosure is not closed")
	}
	return body[start : start+end]
}

// D13 (PR-1329): header bar with search and icon links, footer columns with a
// bottom bar, and a hidden skip link. Category links are menu items. The
// category-menu CSS stays for plugin markup in layout.category_nav.
func TestStorefrontHeader_ChromeLayout(t *testing.T) {
	body := renderThemeHome(t, loadDefaultTheme(t))
	for _, needle := range []string{
		`<header class="site-header">`,
		`<div class="site-shell site-header__bar">`,
		`#search"></use></svg><span class="sr-only">Search</span>`,
		`#user"></use></svg><span class="site-utility__label">`,
		`#shopping-bag"></use></svg>`,
		`<div class="site-nav-panel">`,
		`<div class="site-footer__bottom">`,
		`<p class="site-footer__heading">Shop</p>`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("home missing %q", needle)
		}
	}
	css, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	cssText := string(css)
	for _, needle := range []string{
		"--border-subtle: #e2dbd1;",
		"\"brand search utility\"\n        \"nav nav nav\";",
		"\"menu brand utility\"\n            \"search search search\";",
		"transform: translateY(calc(-100% - 2rem));",
		".site-category-menu > ul {",
		".site-footer > .site-footer__bottom {",
	} {
		if !strings.Contains(cssText, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
	// Buttons and fields use the 4px control radius; the pill alias stays for chips.
	for _, sel := range []string{".button-link {", ".checkout-form button {", ".range-filter button {", ".site-search input {"} {
		at := strings.Index(cssText, sel)
		if at < 0 {
			t.Fatalf("style.css missing %q", sel)
		}
		block := cssText[at : at+strings.Index(cssText[at:], "}")]
		if strings.Contains(block, "var(--radius-sm)") || !strings.Contains(block, "var(--radius-control)") {
			t.Fatalf("%s must use --radius-control:\n%s", sel, block)
		}
	}
	custom, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "custom.css"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(custom), ".site-utility") || strings.Contains(string(custom), "account-pill") {
		t.Fatal("default custom.css is for merchant overrides; header rules live in style.css")
	}
}
