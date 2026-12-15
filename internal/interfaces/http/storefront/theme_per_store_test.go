package storefront_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/infrastructure/themefs"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// writeMarkedTheme writes a minimal theme whose home page and style.css
// carry mark, and loads it.
func writeMarkedTheme(t *testing.T, mark string) *theme.Engine {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml":            "name: " + mark + "\nversion: \"0.1.0\"\n",
		"templates/layout.html": `<!DOCTYPE html><html><head><link rel="stylesheet" href="{{ .Layout.StyleCSSURL }}"></head><body>{{ template "content" . }}</body></html>`,
		"templates/home.html":   `{{ define "content" }}<h1>theme ` + mark + `</h1>{{ end }}{{ template "layout.html" . }}`,
		"static/css/style.css":  "/* " + mark + " */",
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
	engine, err := themeapp.Load(dir, theme.WithSlotSource(nil))
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

type hostStoreRepo struct {
	byHost map[string]*store.Store
	def    *store.Store
}

func (r hostStoreRepo) FindByID(context.Context, string) (*store.Store, error)   { return nil, nil }
func (r hostStoreRepo) FindByCode(context.Context, string) (*store.Store, error) { return nil, nil }
func (r hostStoreRepo) FindByDomain(_ context.Context, host string) (*store.Store, error) {
	return r.byHost[host], nil
}
func (r hostStoreRepo) FindDefault(context.Context) (*store.Store, error) { return r.def, nil }
func (r hostStoreRepo) FindAll(context.Context) ([]store.Store, error)    { return nil, nil }
func (r hostStoreRepo) Create(context.Context, *store.Store) error        { return nil }
func (r hostStoreRepo) Update(context.Context, *store.Store) error        { return nil }

// PR-2220: each host renders and serves the theme of its store; a store
// without its own theme uses the default store's.
func TestStorefront_ThemePerStore(t *testing.T) {
	pl := &store.Store{ID: "pl", Code: "pl", Name: "PL", Language: "pl", Country: "PL", Currency: "PLN"}
	de := &store.Store{ID: "de", Code: "de", Name: "DE", Language: "de", Country: "DE", Currency: "EUR"}
	cz := &store.Store{ID: "cz", Code: "cz", Name: "CZ", Language: "cs", Country: "CZ", Currency: "CZK"}
	repo := hostStoreRepo{byHost: map[string]*store.Store{"pl.test": pl, "de.test": de, "cz.test": cz}, def: pl}

	h := storefront.NewStorefrontHandler(writeMarkedTheme(t, "alpha"), &mockStorefrontRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock())
	h.SetStoreEngine("de", writeMarkedTheme(t, "beta"), "beta")

	router := httpshared.NewRouter()
	router.Use(httpshared.StoreMiddleware(repo, logger.NewWithWriter(io.Discard, "error")))
	router.HandleFunc("GET /{$}", h.Home())
	router.Handle("GET /static/{path...}", themefs.StaticHandler(h.ThemeStaticRoots, true))
	serve := router.Handler()

	get := func(host, path string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		serve.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s%s: status %d: %s", host, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	for host, want := range map[string]string{"pl.test": "alpha", "de.test": "beta", "cz.test": "alpha"} {
		home := get(host, "/")
		if !strings.Contains(home, "<h1>theme "+want+"</h1>") {
			t.Errorf("%s home = %s, want theme %s", host, home, want)
		}
		if css := get(host, "/static/css/style.css"); css != "/* "+want+" */" {
			t.Errorf("%s style.css = %q, want theme %s", host, css, want)
		}
	}

	// Removing the store's own theme falls back to the default store's.
	h.SetStoreEngine("de", nil, "")
	if home := get("de.test", "/"); !strings.Contains(home, "<h1>theme alpha</h1>") {
		t.Errorf("de.test after removal = %s, want theme alpha", home)
	}
}
