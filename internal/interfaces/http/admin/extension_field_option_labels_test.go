package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type adminOptionLanguages struct {
	langs []string
	err   error
}

func (a adminOptionLanguages) Languages(context.Context) ([]string, error) { return a.langs, a.err }

func TestExtensionFieldAdminHandler_OptionLabelsRoundTrip(t *testing.T) {
	svc := extensionapp.NewFieldService(extensionapp.NewRegistry(), newMockExtensionFieldRepo()).
		WithLanguages(adminOptionLanguages{langs: []string{"pl", "en"}})
	router := newExtensionFieldAdminRouter(admin.NewExtensionFieldAdminHandler(svc))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/extensions/fields", extensionFieldBody(t, map[string]interface{}{
		"code":  "acme.gift.wrap",
		"label": "Wrap",
		"type":  "enum",
		"scope": "cart_item",
		"validation": map[string]interface{}{
			"options": []string{"red", "gold, matte"},
			"option_labels": map[string]interface{}{
				"red": map[string]interface{}{"label": "Red", "labels": map[string]string{"PL": "Czerwony"}},
			},
		},
	}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body: %s", rec.Code, rec.Body.String())
	}
	want := map[string]interface{}{"red": map[string]interface{}{"label": "Red", "labels": map[string]interface{}{"pl": "Czerwony"}}}
	assertOptionLabels(t, rec.Body.Bytes(), want)

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/extensions/fields/acme.gift.wrap", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d; body: %s", rec.Code, rec.Body.String())
	}
	assertOptionLabels(t, rec.Body.Bytes(), want)
	if !strings.Contains(rec.Body.String(), `"options":["red","gold, matte"]`) {
		t.Fatalf("options changed: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("PUT", "/api/v1/admin/extensions/fields/acme.gift.wrap", extensionFieldBody(t, map[string]interface{}{
		"label": "Wrap",
		"type":  "enum",
		"scope": "cart_item",
		"validation": map[string]interface{}{
			"options":       []string{"red"},
			"option_labels": map[string]interface{}{"red": map[string]interface{}{"labels": map[string]string{"de": "Rot"}}},
		},
	}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `label for \"de\"`) {
		t.Fatalf("unknown language status = %d; body: %s", rec.Code, rec.Body.String())
	}
}

func assertOptionLabels(t *testing.T, raw []byte, want map[string]interface{}) {
	t.Helper()
	var body struct {
		Data struct {
			Field struct {
				Validation struct {
					OptionLabels map[string]interface{} `json:"option_labels"`
				} `json:"validation"`
			} `json:"field"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode: %v; body %s", err, raw)
	}
	if !reflect.DeepEqual(body.Data.Field.Validation.OptionLabels, want) {
		t.Fatalf("option_labels = %#v, want %#v", body.Data.Field.Validation.OptionLabels, want)
	}
}

func TestExtensionFieldAdminHandler_OptionLanguages(t *testing.T) {
	cases := []struct {
		name   string
		svc    *extensionapp.FieldService
		status int
		body   string
	}{
		{"none", extensionapp.NewFieldService(extensionapp.NewRegistry(), newMockExtensionFieldRepo()), http.StatusOK, `{"data":{"languages":[]}`},
		{"stores", extensionapp.NewFieldService(extensionapp.NewRegistry(), newMockExtensionFieldRepo()).WithLanguages(adminOptionLanguages{langs: []string{"pl", "en"}}), http.StatusOK, `{"data":{"languages":["pl","en"]}`},
		{"error", extensionapp.NewFieldService(extensionapp.NewRegistry(), newMockExtensionFieldRepo()).WithLanguages(adminOptionLanguages{err: errors.New("db down")}), http.StatusInternalServerError, `"code":"internal"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := admin.NewExtensionFieldAdminHandler(c.svc)
			rec := httptest.NewRecorder()
			h.OptionLanguages()(rec, httptest.NewRequest("GET", "/api/v1/admin/extensions/option-languages", nil))
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.body) || strings.Contains(rec.Body.String(), "db down") {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}
