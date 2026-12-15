package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/wording"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type memTranslations struct {
	rows map[[2]string]string
}

func (m *memTranslations) FindByKeyAndLanguage(_ context.Context, key, lang string) (*translation.Translation, error) {
	v, ok := m.rows[[2]string{key, lang}]
	if !ok {
		return nil, nil
	}
	return &translation.Translation{Key: key, Language: lang, Value: v}, nil
}

func (m *memTranslations) ListByLanguage(_ context.Context, lang string) ([]translation.Translation, error) {
	var out []translation.Translation
	for k, v := range m.rows {
		if k[1] == lang {
			out = append(out, translation.Translation{Key: k[0], Language: k[1], Value: v})
		}
	}
	return out, nil
}

func (m *memTranslations) Upsert(_ context.Context, t *translation.Translation) error {
	m.rows[[2]string{t.Key, t.Language}] = t.Value
	return nil
}

func (m *memTranslations) Delete(_ context.Context, key, lang string) error {
	if _, ok := m.rows[[2]string{key, lang}]; !ok {
		return translation.ErrNotFound
	}
	delete(m.rows, [2]string{key, lang})
	return nil
}

type wordingStores struct {
	store.StoreRepository
}

func (wordingStores) FindAll(context.Context) ([]store.Store, error) {
	return []store.Store{{ID: "s1", Language: "en", ExtraLanguages: []string{"pl"}}}, nil
}

func wordingRouter(t *testing.T) (*http.ServeMux, *i18n.Catalog, *[]string) {
	t.Helper()
	source, err := i18n.NewPack("en.yaml", "en", map[string]i18n.Message{
		"Add to cart":  {Text: "Add to cart"},
		"{count} item": {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{"Add to cart": {Text: "Dodaj do koszyka"}})
	if err != nil {
		t.Fatal(err)
	}
	packs := i18n.NewCatalog(i18n.NewPackLayer(pl), i18n.NewPackLayer(source))
	layer := i18n.NewOverrideLayer()
	var purged []string
	svc := wording.NewService(wording.Config{
		Repo: &memTranslations{rows: map[[2]string]string{}}, Stores: wordingStores{},
		Source: source, Packs: packs, Layer: layer,
		AfterChange: func(_ context.Context, lang string) { purged = append(purged, lang) },
	})
	h := admin.NewWordingAdminHandler(svc, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/wording", h.Languages())
	mux.Handle("GET /api/v1/admin/wording/{language}", h.List())
	mux.Handle("PUT /api/v1/admin/wording/{language}", h.Put())
	mux.Handle("DELETE /api/v1/admin/wording/{language}", h.Delete())
	return mux, packs.WithOverrides(layer), &purged
}

func doWording(t *testing.T, mux *http.ServeMux, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	return rec
}

func TestWordingAdmin_ListSaveDelete(t *testing.T) {
	mux, catalog, purged := wordingRouter(t)

	rec := doWording(t, mux, http.MethodGet, "/api/v1/admin/wording", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"languages":["en","pl"]`)) {
		t.Fatalf("languages: %d %s", rec.Code, rec.Body.String())
	}

	rec = doWording(t, mux, http.MethodPut, "/api/v1/admin/wording/pl", map[string]interface{}{"msgid": "Add to cart", "text": "Kup teraz"})
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	if got := catalog.Lookup("pl", "Add to cart"); got != "Kup teraz" {
		t.Errorf("catalog after put: %q", got)
	}
	if len(*purged) != 1 || (*purged)[0] != "pl" {
		t.Errorf("purged %v", *purged)
	}

	forms := map[string]string{"one": "{count} rzecz", "few": "{count} rzeczy", "many": "{count} rzeczy", "other": "{count} rzeczy"}
	rec = doWording(t, mux, http.MethodPut, "/api/v1/admin/wording/pl", map[string]interface{}{"msgid": "{count} item", "forms": forms})
	if rec.Code != http.StatusOK {
		t.Fatalf("put plural: %d %s", rec.Code, rec.Body.String())
	}

	rec = doWording(t, mux, http.MethodGet, "/api/v1/admin/wording/pl", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Language    string   `json:"language"`
		PluralForms []string `json:"plural_forms"`
		Messages    []struct {
			Msgid      string `json:"msgid"`
			Plural     bool   `json:"plural"`
			Translated bool   `json:"translated"`
			Pack       struct {
				Text  string            `json:"text"`
				Forms map[string]string `json:"forms"`
			} `json:"pack"`
			Override *struct {
				Text  string            `json:"text"`
				Forms map[string]string `json:"forms"`
			} `json:"override"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(env.Data, &listing); err != nil {
		t.Fatal(err)
	}
	if listing.Language != "pl" || len(listing.PluralForms) != 4 || len(listing.Messages) != 2 {
		t.Fatalf("listing = %+v", listing)
	}
	add, item := listing.Messages[0], listing.Messages[1]
	if add.Pack.Text != "Dodaj do koszyka" || !add.Translated || add.Override == nil || add.Override.Text != "Kup teraz" {
		t.Errorf("Add to cart = %+v", add)
	}
	if !item.Plural || item.Translated || item.Pack.Forms["other"] != "{count} items" || item.Override == nil || item.Override.Forms["one"] != "{count} rzecz" {
		t.Errorf("{count} item = %+v", item)
	}

	rec = doWording(t, mux, http.MethodDelete, "/api/v1/admin/wording/pl?msgid="+url.QueryEscape("Add to cart"), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if got := catalog.Lookup("pl", "Add to cart"); got != "Dodaj do koszyka" {
		t.Errorf("catalog after delete: %q", got)
	}
	rec = doWording(t, mux, http.MethodDelete, "/api/v1/admin/wording/pl?msgid="+url.QueryEscape("Add to cart"), nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("second delete: %d", rec.Code)
	}
}

func TestWordingAdmin_Rejects(t *testing.T) {
	mux, _, purged := wordingRouter(t)
	for _, tc := range []struct {
		name, method, path string
		body               interface{}
		code               int
	}{
		{"unknown language", http.MethodGet, "/api/v1/admin/wording/de", nil, http.StatusNotFound},
		{"missing msgid", http.MethodPut, "/api/v1/admin/wording/pl", map[string]interface{}{"text": "x"}, http.StatusUnprocessableEntity},
		{"text and forms", http.MethodPut, "/api/v1/admin/wording/pl", map[string]interface{}{"msgid": "Add to cart", "text": "x", "forms": map[string]string{"other": "y"}}, http.StatusUnprocessableEntity},
		{"plain text for plural", http.MethodPut, "/api/v1/admin/wording/pl", map[string]interface{}{"msgid": "{count} item", "text": "{count}"}, http.StatusUnprocessableEntity},
		{"bad json", http.MethodPut, "/api/v1/admin/wording/pl", "nope", http.StatusUnprocessableEntity},
		{"delete without msgid", http.MethodDelete, "/api/v1/admin/wording/pl", nil, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doWording(t, mux, tc.method, tc.path, tc.body)
			if rec.Code != tc.code {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.code, rec.Body.String())
			}
		})
	}
	if len(*purged) != 0 {
		t.Errorf("rejected requests purged %v", *purged)
	}
}
