package theme_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/i18n"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// PR-2235: <theme>/i18n/<lang>.yaml sits above the shop catalog; a child
// theme's pack wins over its parent's.
func TestLoad_ThemePacks(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"parent/theme.yaml":          "name: parent\nversion: \"1\"\n",
		"parent/templates/home.html": `{{ t "Cart" }}|{{ t "Home" }}|{{ t "Shop" }}|{{ t "Other" }}`,
		"parent/i18n/pl.yaml":        "language: pl\nmessages:\n  \"Cart\": \"Koszyk rodzica\"\n  \"Home\": \"Start\"\n",
		"child/theme.yaml":           "name: child\nversion: \"1\"\nparent: ../parent\n",
		"child/i18n/pl.yaml":         "language: pl\nmessages:\n  \"Cart\": \"Koszyk dziecka\"\n",
	})
	shop, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{"Shop": {Text: "Sklep"}, "Home": {Text: "Główna"}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := themeapp.Load(filepath.Join(root, "child"), domtheme.WithMessages(i18n.NewCatalog(i18n.NewPackLayer(shop))))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.Render(&buf, "pl", "home", nil); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Koszyk dziecka|Start|Sklep|Other"; got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
	if got := e.Translate("pl", "Cart"); got != "Koszyk dziecka" {
		t.Fatalf("Translate = %q", got)
	}

	// Without a shop catalog the theme packs still apply.
	e2, err := themeapp.Load(filepath.Join(root, "child"))
	if err != nil {
		t.Fatal(err)
	}
	if got := e2.Translate("pl", "Home"); got != "Start" {
		t.Fatalf("theme packs alone: %q", got)
	}
}

func TestLoad_InvalidThemePack(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"bad/theme.yaml":          "name: bad\nversion: \"1\"\n",
		"bad/templates/home.html": `x`,
		"bad/i18n/pl.yaml":        "language: pl\nmessages:\n  \"{count} item\":\n    one: \"x\"\n",
	})
	_, err := themeapp.Load(filepath.Join(root, "bad"))
	if err == nil || !strings.Contains(err.Error(), "pl.yaml") || !strings.Contains(err.Error(), "{count} item") {
		t.Fatalf("err = %v", err)
	}
}

// PR-2236: the page's script messages are the t('…') msgids of the theme's
// static JS, child and parent; *.min.js, x.t() and tn are not read.
func TestLoad_ScriptMessages(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"parent/theme.yaml":             "name: parent\nversion: \"1\"\n",
		"parent/templates/home.html":    `<script type="application/json" id="i18n">{{ script_messages }}</script>`,
		"parent/static/js/a.js":         `button.textContent = t("Close");`,
		"child/theme.yaml":              "name: child\nversion: \"1\"\nparent: ../parent\n",
		"child/static/js/nested/b.js":   "x.t('Skip'); label = t('Open'); n = tn('{count} file', 2);",
		"child/static/js/vendor.min.js": `t("Min")`,
	})
	shop, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"Close": {Text: "Zamknij"}, "Open": {Text: "Otwórz"}, "Skip": {Text: "Pomiń"}, "Min": {Text: "Mini"},
	})
	if err != nil {
		t.Fatal(err)
	}
	e, err := themeapp.Load(filepath.Join(root, "child"), domtheme.WithMessages(i18n.NewCatalog(i18n.NewPackLayer(shop))))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.Render(&buf, "pl", "home", nil); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), `<script type="application/json" id="i18n">{"Close":"Zamknij","Open":"Otwórz"}</script>`; got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
}
