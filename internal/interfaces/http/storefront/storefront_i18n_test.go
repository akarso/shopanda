package storefront

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// i18nTestHandler is a handler whose theme has storefront.messages, an
// i18n/pl.yaml, and installed packs for pl and de (PR-2235).
func i18nTestHandler(t *testing.T) *StorefrontHandler {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml": "name: words\nversion: \"0.1.0\"\nstorefront:\n  messages:\n" +
			"    \"Home\": \"Start here\"\n" +
			"    \"cart is empty\": \"Your basket is empty.\"\n",
		"templates/layout.html": `<!DOCTYPE html><html><body></body></html>`,
		"templates/home.html":   `{{ template "layout.html" . }}`,
		"i18n/pl.yaml":          "language: pl\nmessages:\n  \"Home\": \"Strona główna\"\n",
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
		"Home":           {Text: "Dom"},
		"Categories":     {Text: "Kategorie"},
		"{count} item":   {Plural: map[string]string{"one": "{count} produkt", "few": "{count} produkty", "many": "{count} produktów", "other": "{count} produktu"}},
		"Cart is empty.": {Text: "Koszyk jest pusty."},
	})
	if err != nil {
		t.Fatal(err)
	}
	de, err := i18n.NewPack("de.yaml", "de", map[string]i18n.Message{
		"Home": {Text: "Startseite"},
	})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := themeapp.Load(dir, theme.WithSlotSource(nil), theme.WithMessages(i18n.NewCatalog(i18n.NewPackLayer(pl, de))))
	if err != nil {
		t.Fatal(err)
	}
	return &StorefrontHandler{engine: engine}
}

func i18nCtx(lang string) context.Context {
	ctx := store.WithStore(context.Background(), &store.Store{Language: "en"})
	return translation.WithLanguage(ctx, lang)
}

// PR-2235: Go text follows the request language; storefront.messages is the
// primary language's wording only, the theme's i18n/<lang>.yaml beats packs.
func TestStorefrontT_RequestLanguage(t *testing.T) {
	h := i18nTestHandler(t)
	cases := []struct{ lang, msgid, want string }{
		{"en", "Home", "Start here"},       // storefront.messages, primary language
		{"pl", "Home", "Strona główna"},    // theme i18n/pl.yaml over the pack
		{"de", "Home", "Startseite"},       // installed pack
		{"pl", "Categories", "Kategorie"},  // pack
		{"en", "Categories", "Categories"}, // msgid
	}
	for _, c := range cases {
		if got := h.T(i18nCtx(c.lang), c.msgid); got != c.want {
			t.Errorf("T(%s, %q) = %q, want %q", c.lang, c.msgid, got, c.want)
		}
	}
	if got := h.text(i18nCtx("pl")).Tn("{count} item", 3); got != "3 produkty" {
		t.Errorf("Tn(pl, 3) = %q", got)
	}
	if got := h.Tn(i18nCtx("en"), "{count} item", 1); got != "1 item" {
		t.Errorf("Tn(en, 1) = %q", got)
	}
}

// PR-2235: a server message shows the pack's wording of its sentence form,
// the theme's in the primary language, else the service's text unchanged.
func TestStorefrontCustomerErrorText_Translated(t *testing.T) {
	h := i18nTestHandler(t)
	err := apperror.New(apperror.CodeValidation, "cart is empty")
	if got := h.customerErrorText(i18nCtx("pl"), err); got != "Koszyk jest pusty." {
		t.Errorf("pl = %q", got)
	}
	if got := h.customerErrorText(i18nCtx("en"), err); got != "Your basket is empty." {
		t.Errorf("en = %q", got)
	}
	if got := h.customerErrorText(i18nCtx("de"), err); got != "cart is empty" {
		t.Errorf("de = %q, want the raw text", got)
	}
	if got := h.shopMessage(i18nCtx("de"), "cart is empty"); got != "Cart is empty." {
		t.Errorf("shopMessage de = %q", got)
	}
}

// PR-2239: a merchant override beats theme.yaml storefront.messages too.
func TestStorefrontT_MerchantOverrideBeatsThemeMessages(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"theme.yaml": "name: words\nversion: \"0.1.0\"\nstorefront:\n  messages:\n" +
			"    \"Home\": \"Start here\"\n" +
			"    \"cart is empty\": \"Your basket is empty.\"\n",
		"templates/layout.html": `<!DOCTYPE html><html><body></body></html>`,
		"templates/home.html":   `{{ template "layout.html" . }}`,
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
	overrides := i18n.NewOverrideLayer()
	overrides.Replace(map[string]map[string]i18n.Message{"en": {
		"Home":           {Text: "Welcome"},
		"Cart is empty.": {Text: "Nothing here yet."},
	}})
	catalog := i18n.NewCatalog().WithOverrides(overrides)
	engine, err := themeapp.Load(dir, theme.WithSlotSource(nil), theme.WithMessages(catalog))
	if err != nil {
		t.Fatal(err)
	}
	h := (&StorefrontHandler{engine: engine}).WithWordingOverrides(overrides)
	if got := h.T(i18nCtx("en"), "Home"); got != "Welcome" {
		t.Errorf("T(Home) = %q, want the override", got)
	}
	if got := h.shopMessage(i18nCtx("en"), "cart is empty"); got != "Nothing here yet." {
		t.Errorf("shopMessage = %q, want the override", got)
	}
	overrides.Replace(nil)
	if got := h.T(i18nCtx("en"), "Home"); got != "Start here" {
		t.Errorf("without override: %q, want the theme text", got)
	}
}
