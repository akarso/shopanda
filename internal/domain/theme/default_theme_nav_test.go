package theme_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/theme"
)

// PR-1908: on narrow screens the menu toggle is the hamburger alone. "Menu"
// stays in the summary for screen readers; with no icon sprite it is shown,
// so the control is never blank.
func TestDefaultTheme_MenuToggleIsIconOnly(t *testing.T) {
	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	summaryRE := regexp.MustCompile(`<summary class="site-nav-disclosure__summary">(.*?)</summary>`)
	render := func(iconsURL string) string {
		t.Helper()
		var page bytes.Buffer
		if err := engine.Render(&page, "en", "home", map[string]interface{}{
			"Layout": map[string]interface{}{
				"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{},
				"IconsURL": iconsURL,
			},
			"Blocks": []interface{}{},
		}); err != nil {
			t.Fatalf("Render: %v", err)
		}
		m := summaryRE.FindStringSubmatch(page.String())
		if m == nil {
			t.Fatal("menu summary not found")
		}
		return m[1]
	}
	withIcons := render("/static/icons.svg")
	if !strings.Contains(withIcons, `#menu"></use></svg><span class="sr-only">Menu</span>`) {
		t.Fatalf("with icons, Menu must be screen-reader text after the hamburger: %s", withIcons)
	}
	if strings.Count(withIcons, "Menu") != 1 {
		t.Fatalf("Menu must appear once: %s", withIcons)
	}
	if plain := render(""); plain != "Menu" {
		t.Fatalf("without icons the summary must show Menu, got %q", plain)
	}

	css, err := os.ReadFile(filepath.Join(defaultThemeDir(t), "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	// The narrow-screen rule is the one that shows the summary.
	at := strings.Index(string(css), "    .site-nav-disclosure__summary {\n        display: inline-flex;")
	if at < 0 {
		t.Fatal("style.css missing the narrow-screen menu summary rule")
	}
	rule := string(css)[at:]
	rule = rule[:strings.Index(rule, "}")]
	for _, want := range []string{"min-width: 2.75rem;", "min-height: 2.75rem;", "justify-content: center;"} {
		if !strings.Contains(rule, want) {
			t.Errorf("narrow menu summary missing %q (44px hit area)", want)
		}
	}
}
