package storefront_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// D7 (PR-1326): the storefront dark scheme follows the system unless the
// visitor chose light, the toggle forces dark, the choice is applied before
// the stylesheet, and CMS pages get readable typography.
func TestStorefrontDarkScheme_TokensBootAndToggle(t *testing.T) {
	root := filepath.Join(repoThemesRoot(t), "default")
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	css := read("static/css/style.css")
	for _, needle := range []string{
		"@media (prefers-color-scheme: dark) {\n    :root:not([data-theme=\"light\"]) {",
		":root[data-theme=\"dark\"] {",
		"--surface: #161410;",
		"--surface-raised: #221f1b;",
		"--text: #f7f4ef;",
		"--text-muted: #b7aea3;",
		"--border: #7a726a;",
		"--accent: #f7f4ef;",
		"--accent-contrast: #1a1814;",
		"--danger: #ffb4b0;",
		"--warning: #f0c27a;",
		"--success: #8fd4a8;",
		"color-scheme: dark;",
		"color-scheme: light;",
		".scheme-toggle[hidden] {",
		".rich-text h2 {",
	} {
		if !strings.Contains(css, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
	if strings.Count(css, "--surface: #161410;") != 2 {
		t.Fatal("dark tokens must exist for both the system query and the dark toggle")
	}

	layout := read("templates/layout.html")
	boot := strings.Index(layout, `localStorage.getItem("shopanda-theme")`)
	style := strings.Index(layout, `<link rel="stylesheet" href="{{ .Layout.StyleCSSURL }}">`)
	if boot < 0 || style < 0 || boot > style {
		t.Fatal("layout.html must apply the stored scheme before the stylesheet")
	}
	if !strings.Contains(layout[:boot], `<script{{ if .Layout.CSPEnabled }} nonce="{{ .Layout.CSPNonce }}"{{ end }}>`) {
		t.Fatal("scheme boot script must carry the CSP nonce")
	}

	header := read("templates/_header.html")
	if !strings.Contains(header, `class="scheme-toggle" data-scheme-toggle aria-label="{{ t "Color scheme: system" }}" hidden>`) {
		t.Fatal("scheme toggle must render hidden until the script binds it")
	}

	body := renderThemeHome(t, loadDefaultTheme(t))
	if !strings.Contains(body, `data-scheme-toggle`) || !strings.Contains(body, `#moon"></use>`) || !strings.Contains(body, `#sun"></use>`) {
		t.Fatal("home header missing the scheme toggle and its icons")
	}
}
