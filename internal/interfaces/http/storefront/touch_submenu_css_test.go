package storefront_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PR-2122: nav-disclosure.js opens a header submenu on a touch tablet by
// adding is-submenu-open; the wide-screen rule must show it like :hover.
func TestStorefrontTouchSubmenu_StylesheetShowsOpenItem(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	rule := ".site-nav li:hover > ul,\n    .site-nav li:focus-within > ul,\n    .site-nav li.is-submenu-open > ul {\n        display: flex;"
	if !strings.Contains(string(b), rule) {
		t.Fatalf("style.css must show .site-nav li.is-submenu-open > ul with the hover rule")
	}
}
