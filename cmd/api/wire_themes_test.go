package main

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	domconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/store"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type themeTestConfig map[string]interface{}

func (c themeTestConfig) Get(_ context.Context, key string) (interface{}, error) { return c[key], nil }
func (c themeTestConfig) Set(_ context.Context, key string, v interface{}) error {
	c[key] = v
	return nil
}
func (c themeTestConfig) SetMany(_ context.Context, m map[string]interface{}) error {
	for k, v := range m {
		c[k] = v
	}
	return nil
}
func (c themeTestConfig) Delete(_ context.Context, key string) error {
	delete(c, key)
	return nil
}
func (c themeTestConfig) All(context.Context) ([]domconfig.Entry, error) { return nil, nil }

func writeWireTheme(t *testing.T, root, code string) string {
	t.Helper()
	dir := filepath.Join(root, code)
	for name, body := range map[string]string{
		"theme.yaml":            "name: " + code + "\nversion: \"0.1.0\"\n",
		"templates/layout.html": `<html><body>{{ template "content" . }}</body></html>`,
		"templates/home.html":   `{{ define "content" }}` + code + `{{ end }}{{ template "layout.html" . }}`,
		"static/css/style.css":  code,
	} {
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

// PR-2220: boot loads the theme of every store with its own activation, and
// activating any store's theme swaps that store's engine without a restart.
func TestStorefrontThemes_BootAndActivatePerStore(t *testing.T) {
	root := t.TempDir()
	alpha := writeWireTheme(t, root, "alpha")
	writeWireTheme(t, root, "beta")
	gamma := writeWireTheme(t, root, "gamma")
	cfg := themeTestConfig{"store::de::appearance.active_theme": "beta"}
	catalog := &themeapp.Catalog{ThemesDir: root, ThemePath: alpha, Config: cfg}
	log := logger.NewWithWriter(io.Discard, "error")

	engine, err := themeapp.Load(alpha, domtheme.WithSlotSource(nil))
	if err != nil {
		t.Fatal(err)
	}
	h := storefront.NewStorefrontHandler(engine, nil, nil, composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), nil)
	purges := 0
	themes := &storefrontThemes{
		handler: h, opts: []domtheme.Option{domtheme.WithSlotSource(nil)}, log: log, defaultStoreID: "pl",
		clearCaches: func() error { purges++; return nil },
		paths:       map[string]string{}, codes: map[string]string{}, cancel: map[string]context.CancelFunc{}, gen: map[string]uint64{},
	}
	themes.bootDefault(alpha, "alpha")
	stores := []store.Store{{ID: "pl"}, {ID: "de"}, {ID: "cz"}}
	if err := themes.bootStores(context.Background(), stores, catalog); err != nil {
		t.Fatal(err)
	}

	themeOf := func(storeID string) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/static/css/style.css", nil)
		req = req.WithContext(store.WithStore(req.Context(), &store.Store{ID: storeID}))
		roots := h.ThemeStaticRoots(req)
		if len(roots) == 0 {
			t.Fatalf("store %s: no static roots", storeID)
		}
		return filepath.Base(filepath.Dir(roots[0]))
	}
	for id, want := range map[string]string{"pl": "alpha", "de": "beta", "cz": "alpha"} {
		if got := themeOf(id); got != want {
			t.Errorf("boot: store %s theme = %s, want %s", id, got, want)
		}
	}

	// Activate gamma for cz (no activation before): only cz changes.
	if err := themes.activated("cz", gamma, "gamma"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"pl": "alpha", "de": "beta", "cz": "gamma"} {
		if got := themeOf(id); got != want {
			t.Errorf("after cz activation: store %s theme = %s, want %s", id, got, want)
		}
	}
	// Activate gamma for the default store: stores without their own follow.
	if err := themes.activated("pl", gamma, "gamma"); err != nil {
		t.Fatal(err)
	}
	if themeOf("pl") != "gamma" || themeOf("de") != "beta" {
		t.Errorf("after default activation: pl %s de %s", themeOf("pl"), themeOf("de"))
	}
	if purges != 2 {
		t.Errorf("page cache purges = %d, want 2 (one per activation)", purges)
	}
}

// A store theme that does not load is logged at boot and the store keeps
// the default store's theme.
func TestStorefrontThemes_BrokenStoreThemeFallsBack(t *testing.T) {
	root := t.TempDir()
	alpha := writeWireTheme(t, root, "alpha")
	broken := filepath.Join(root, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "theme.yaml"), []byte("name: broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := themeTestConfig{"store::de::appearance.active_theme": "broken"}
	catalog := &themeapp.Catalog{ThemesDir: root, ThemePath: alpha, Config: cfg}
	var logs strings.Builder
	engine, err := themeapp.Load(alpha, domtheme.WithSlotSource(nil))
	if err != nil {
		t.Fatal(err)
	}
	h := storefront.NewStorefrontHandler(engine, nil, nil, composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), nil)
	themes := &storefrontThemes{
		handler: h, opts: []domtheme.Option{domtheme.WithSlotSource(nil)}, log: logger.NewWithWriter(&logs, "warn"), defaultStoreID: "pl",
		clearCaches: func() error { return nil },
		paths:       map[string]string{}, codes: map[string]string{}, cancel: map[string]context.CancelFunc{}, gen: map[string]uint64{},
	}
	themes.bootDefault(alpha, "alpha")
	if err := themes.bootStores(context.Background(), []store.Store{{ID: "pl"}, {ID: "de"}}, catalog); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &store.Store{ID: "de"}))
	if roots := h.ThemeStaticRoots(req); len(roots) == 0 || filepath.Base(filepath.Dir(roots[0])) != "alpha" {
		t.Errorf("de roots = %v, want the default theme", roots)
	}
	if !strings.Contains(logs.String(), "theme.store_load_failed") {
		t.Errorf("logs = %s, want theme.store_load_failed", logs.String())
	}
}
