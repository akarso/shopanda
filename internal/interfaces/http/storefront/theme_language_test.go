package storefront_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-2232: the same storefront page renders in the request language.
func TestStorefront_HomeRendersInRequestLanguage(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml":            "name: words\nversion: \"0.1.0\"\n",
		"templates/layout.html": `<!DOCTYPE html><html><body>{{ template "content" . }}</body></html>`,
		"templates/home.html":   `{{ define "content" }}<h1>{{ t "Welcome to our shop" }}</h1>{{ end }}{{ template "layout.html" . }}`,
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
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"Welcome to our shop": {Text: "Witamy w naszym sklepie"},
	})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := themeapp.Load(dir, theme.WithSlotSource(nil), theme.WithMessages(i18n.NewCatalog(i18n.NewPackLayer(pl))))
	if err != nil {
		t.Fatal(err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock())
	router := httpshared.NewRouter()
	router.HandleFunc("GET /{$}", h.Home())
	serve := router.Handler()

	for lang, want := range map[string]string{
		"pl": "<h1>Witamy w naszym sklepie</h1>",
		"en": "<h1>Welcome to our shop</h1>",
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req = req.WithContext(translation.WithLanguage(req.Context(), lang))
		rec := httptest.NewRecorder()
		serve.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", lang, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: body missing %q:\n%s", lang, want, rec.Body.String())
		}
	}
}
