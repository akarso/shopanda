package admin_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func serveAdminAsset(t *testing.T, path string) string {
	t.Helper()
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d", path, rec.Code)
	}
	return rec.Body.String()
}

// D10 (PR-1316): compact controls, title row, breadcrumb back links.
func TestAdminDensity_CompactControlTokens(t *testing.T) {
	css := serveAdminAsset(t, "/admin/admin.css")
	for _, needle := range []string{
		"--admin-control-height: 2.25rem;",
		"--admin-control-height-sm: 1.75rem;",
		"--pico-form-element-spacing-vertical: 0.3125rem;",
		"--pico-font-size: var(--font-size-md);",
		".admin-page-header {",
		".admin-back a::before {",
		".settings-scope-badge-global {\n    display: none;",
		// Secondary buttons and the file picker sit on the wash; their label
		// must be text, not Pico's white default (about 1.2:1 before).
		"--pico-secondary-inverse: var(--text);",
	} {
		if !strings.Contains(css, needle) {
			t.Errorf("admin.css missing %q", needle)
		}
	}
}

func TestAdminDensity_TitleRowAndBackLinks(t *testing.T) {
	js := serveAdminAsset(t, "/admin/admin.js")
	for _, needle := range []string{
		"function pageHeader(title, actions)",
		`pageHeader('Products', '<button type="button" id="new-product-btn">New Product</button>')`,
		`pageHeader('Categories', '<button type="button" id="new-category-btn">New Category</button>')`,
		`id="new-promotion-btn"`,
		`id="new-coupon-btn"`,
		`id="new-page-btn"`,
		`id="new-attribute-btn"`,
		`id="new-customer-group-btn"`,
	} {
		if !strings.Contains(js, needle) {
			t.Errorf("admin.js missing %q", needle)
		}
	}
	// A back link right after a title means it was not moved above it.
	afterTitle := regexp.MustCompile(`</h2>['"] \+\n\s*['"]<p><a [^\n]*Back to `)
	if loc := afterTitle.FindStringIndex(js); loc != nil {
		t.Errorf("back link still follows the title: %q", js[loc[0]:loc[1]])
	}
	if n := strings.Count(js, `class="admin-back"`) + strings.Count(js, `class=\"admin-back\"`); n < 20 {
		t.Errorf("admin-back links = %d, want at least 20", n)
	}
}
