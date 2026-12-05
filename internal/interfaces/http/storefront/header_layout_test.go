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
		`Menu</summary>`,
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
	if strings.Count(string(icons), "<symbol ") != 1 || !strings.Contains(string(icons), `id="menu"`) {
		t.Fatal("storefront sprite should contain only the menu symbol")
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
		`>Cart preview</summary>`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("signed-in home missing %q", needle)
		}
	}
	nav := disclosureChunk(t, body)
	for _, needle := range []string{`id="site-category-nav-label"`, `Categories`, `href="/categories/clothing"`} {
		if !strings.Contains(nav, needle) {
			t.Fatalf("disclosure missing %q:\n%s", needle, nav)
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
