package storefront_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	corei18n "github.com/akarso/shopanda/i18n"
	"github.com/akarso/shopanda/internal/application/composition"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-2236: default theme pages carry the translations of the theme's
// script texts, and load the helper that reads them.
func TestDefaultTheme_ScriptMessagesInPageLanguage(t *testing.T) {
	core, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		t.Fatal(err)
	}
	// A language without a core pack, so only this pack's texts show.
	de, err := i18n.NewPack("de.yaml", "de", map[string]i18n.Message{
		"Show password": {Text: "Passwort anzeigen"},
		"Close":         {Text: "Schließen"},
		"Home":          {Text: "Startseite"}, // template text, not a script text
	})
	if err != nil {
		t.Fatal(err)
	}
	catalog := i18n.NewCatalog(i18n.NewPackLayer(de), i18n.NewPackLayer(core...))
	engine, err := themeapp.Load(filepath.Join(repoThemesRoot(t), "default"), theme.WithSlotSource(nil), theme.WithMessages(catalog))
	if err != nil {
		t.Fatal(err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock())

	for lang, want := range map[string]string{
		"de": `<script type="application/json" id="i18n">{"Close":"Schließen","Show password":"Passwort anzeigen"}</script>`,
		"en": `<script type="application/json" id="i18n">{}</script>`,
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req = req.WithContext(translation.WithLanguage(req.Context(), lang))
		rec := httptest.NewRecorder()
		newStorefrontRouter(h).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", lang, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, want) {
			t.Errorf("%s: missing %s", lang, want)
		}
		if !strings.Contains(body, "/js/i18n.js") {
			t.Errorf("%s: page does not load js/i18n.js", lang)
		}
	}
}
