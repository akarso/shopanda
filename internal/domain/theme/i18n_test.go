package theme_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/theme"
)

// writeI18nTheme writes a theme whose page and partial call t / tn.
func writeI18nTheme(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml":             "name: i18n\nversion: \"0.1.0\"\n",
		"templates/layout.html":  `<html lang="x">{{ template "content" . }}{{ template "_footer.html" . }}</html>`,
		"templates/_footer.html": `<footer>{{ t "Contact us" }}</footer>`,
		"templates/product.html": `{{ define "content" }}<button>{{ t "Add to cart" }}</button>` +
			`<p>{{ t "Hello, {name}" "name" .Name }}</p>` +
			`<span>{{ tn "{count} item" .Count }}</span>` +
			`<i>{{ t "Sale" }}</i>{{ end }}{{ template "layout.html" . }}`,
	}
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testCatalog(t testing.TB) *i18n.Catalog {
	t.Helper()
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"Add to cart":   {Text: "Dodaj do koszyka"},
		"Hello, {name}": {Text: "Witaj, {name}"},
		"Contact us":    {Text: "Kontakt"},
		"Sale":          {Text: "<b>Promocja</b>"},
		"{count} item": {Plural: map[string]string{
			"one": "{count} produkt", "few": "{count} produkty", "many": "{count} produktów", "other": "{count} produktu",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	en, err := i18n.NewPack("en.yaml", "en", map[string]i18n.Message{
		"{count} item": {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return i18n.NewCatalog(i18n.NewPackLayer(pl, en))
}

type productData struct {
	Name  string
	Count int
}

func render(t *testing.T, e *theme.Engine, lang string, data interface{}) string {
	t.Helper()
	var buf bytes.Buffer
	if err := e.Render(&buf, lang, "product", data); err != nil {
		t.Fatalf("Render(%s): %v", lang, err)
	}
	return buf.String()
}

// PR-2232: one engine renders each language with its own t / tn.
func TestRender_TranslatesPerLanguage(t *testing.T) {
	e, err := themeapp.Load(writeI18nTheme(t), theme.WithMessages(testCatalog(t)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	data := productData{Name: "Ola <3", Count: 5}

	pl := render(t, e, "pl-PL", data)
	for _, want := range []string{
		"<button>Dodaj do koszyka</button>",
		"<p>Witaj, Ola &lt;3</p>",
		"<span>5 produktów</span>",
		"<footer>Kontakt</footer>",
		"<i>&lt;b&gt;Promocja&lt;/b&gt;</i>",
	} {
		if !strings.Contains(pl, want) {
			t.Errorf("pl output missing %q:\n%s", want, pl)
		}
	}

	en := render(t, e, "en", productData{Name: "Ann", Count: 1})
	for _, want := range []string{"<button>Add to cart</button>", "<p>Hello, Ann</p>", "<span>1 item</span>", "<footer>Contact us</footer>"} {
		if !strings.Contains(en, want) {
			t.Errorf("en output missing %q:\n%s", want, en)
		}
	}
	if got := render(t, e, "en", productData{Count: 3}); !strings.Contains(got, "<span>3 items</span>") {
		t.Errorf("en plural: %s", got)
	}
	// Polish again after English: the clone is cached, not rebound.
	if got := render(t, e, "pl", productData{Count: 2}); !strings.Contains(got, "<span>2 produkty</span>") {
		t.Errorf("pl after en: %s", got)
	}
}

func TestRender_ConcurrentLanguages(t *testing.T) {
	e, err := themeapp.Load(writeI18nTheme(t), theme.WithMessages(testCatalog(t)))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := 0; i < 32; i++ {
		lang, want := "pl", "Dodaj do koszyka"
		if i%2 == 1 {
			lang, want = "en", "Add to cart"
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			if err := e.Render(&buf, lang, "product", productData{Count: 1}); err != nil {
				errs <- err.Error()
				return
			}
			if !strings.Contains(buf.String(), want) {
				errs <- lang + ": " + buf.String()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
}

// Without a catalog t / tn show the msgid with its placeholders filled.
func TestRender_NoMessagesShowsMsgid(t *testing.T) {
	e, err := themeapp.Load(writeI18nTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	got := render(t, e, "pl", productData{Name: "Ola", Count: 2})
	for _, want := range []string{"<button>Add to cart</button>", "<p>Hello, Ola</p>", "<span>2 item</span>"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}

func TestRender_TranslateArgumentErrors(t *testing.T) {
	for name, page := range map[string]string{
		"odd args":     `{{ t "Hello, {name}" "name" }}`,
		"non-string":   `{{ t "Hello, {name}" 1 "x" }}`,
		"count string": `{{ tn "{count} item" "three" }}`,
	} {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "templates"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte("name: bad\nversion: \"0.1.0\"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "templates", "page.html"), []byte(page), 0o644)
		e, err := themeapp.Load(dir, theme.WithMessages(testCatalog(t)))
		if err != nil {
			t.Fatalf("%s: load: %v", name, err)
		}
		var buf bytes.Buffer
		if err := e.Render(&buf, "pl", "page", nil); err == nil {
			t.Errorf("%s: expected render error, got %q", name, buf.String())
		}
	}
}

func BenchmarkRender(b *testing.B) {
	dir := writeI18nTheme(b)
	data := productData{Name: "Ola", Count: 5}
	for _, bc := range []struct {
		name string
		opts []theme.Option
	}{
		{"no_messages", nil},
		{"clones", []theme.Option{theme.WithMessages(testCatalog(b))}},
	} {
		e, err := themeapp.Load(dir, bc.opts...)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(bc.name, func(b *testing.B) {
			var buf bytes.Buffer
			for i := 0; i < b.N; i++ {
				buf.Reset()
				if err := e.Render(&buf, "pl", "product", data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A value is not substituted again; an unknown placeholder stays as written.
func TestRender_PlaceholdersOnePass(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "templates"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte("name: p\nversion: \"0.1.0\"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "templates", "page.html"), []byte(`{{ t "Hi {name}, {other} {" "name" "{other}" }}`), 0o644)
	e, err := themeapp.Load(dir, theme.WithMessages(testCatalog(t)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.Render(&buf, "pl", "page", nil); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Hi {other}, {other} {"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// PR-2235: Go code translates through the engine like templates do.
func TestEngine_Translate(t *testing.T) {
	e, err := themeapp.Load(writeI18nTheme(t), theme.WithMessages(testCatalog(t)))
	if err != nil {
		t.Fatal(err)
	}
	if got := e.Translate("pl", "Hello, {name}", "name", "Ola"); got != "Witaj, Ola" {
		t.Errorf("Translate = %q", got)
	}
	if got := e.TranslatePlural("pl", "{count} item", 3); got != "3 produkty" {
		t.Errorf("TranslatePlural = %q", got)
	}
	if got := e.Translate("pl", "Hello, {name}", "name"); got != "Witaj, {name}" {
		t.Errorf("odd args keep the text unfilled: %q", got)
	}
	var none *theme.Engine
	if got := none.Translate("pl", "Hi {x}", "x", 1); got != "Hi 1" {
		t.Errorf("nil engine = %q", got)
	}
}

// PR-2236: script_messages is JSON of the translated script texts only, so
// an English page carries {}; markup in a translation cannot end the script.
func TestRender_ScriptMessages(t *testing.T) {
	dir := writeI18nTheme(t)
	page := `{{ define "content" }}<script type="application/json" id="i18n">{{ script_messages }}</script>{{ end }}{{ template "layout.html" . }}`
	if err := os.WriteFile(filepath.Join(dir, "templates", "scripts.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := themeapp.Load(dir, theme.WithMessages(testCatalog(t)),
		theme.WithScriptMessages([]string{"Sale", "Add to cart", "Not translated"}))
	if err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{
		"pl": `<script type="application/json" id="i18n">{"Add to cart":"Dodaj do koszyka","Sale":"\u003cb\u003ePromocja\u003c/b\u003e"}</script>`,
		"en": `<script type="application/json" id="i18n">{}</script>`,
	} {
		var buf bytes.Buffer
		if err := e.Render(&buf, lang, "scripts", nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), want) {
			t.Errorf("%s: got %s\nwant %s", lang, buf.String(), want)
		}
	}
}
