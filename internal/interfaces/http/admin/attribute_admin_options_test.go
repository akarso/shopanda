package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
)

// PR-1948: options are {value, label, labels}; plain strings still work.
func TestAttributeAdminHandler_OptionObjectsAndStrings(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	router := newAttributeAdminRouter(admin.NewAttributeAdminHandler(store))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", strings.NewReader(
		`{"code":"genre","label":"Genre","type":"select","options":["vinyl",{"value":"books, magazines","label":"Books","labels":{"pl":"Książki"}}]}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/attributes/genre", nil))
	var resp struct {
		Data struct {
			Attribute struct {
				Options json.RawMessage `json:"options"`
			} `json:"attribute"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v; body: %s", err, rec.Body.String())
	}
	want := `[{"value":"vinyl"},{"value":"books, magazines","label":"Books","labels":{"pl":"Książki"}}]`
	if got := string(resp.Data.Attribute.Options); got != want {
		t.Fatalf("options = %s, want %s", got, want)
	}

	for name, body := range map[string]string{
		"duplicate value": `{"label":"Genre","type":"select","options":["a","a"]}`,
		"number option":   `{"label":"Genre","type":"select","options":[3]}`,
	} {
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/attributes/genre", strings.NewReader(body)))
		if rec.Code < 400 || rec.Code >= 500 {
			t.Errorf("%s: status = %d; body: %s", name, rec.Code, rec.Body.String())
		}
	}
}

type attrAdminLanguages []string

func (l attrAdminLanguages) Languages(context.Context) ([]string, error) { return l, nil }

// The create and update answers show what was saved, not the request.
func TestAttributeAdminHandler_AnswersWithSavedOptions(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin()).WithLanguages(attrAdminLanguages{"pl"})
	router := newAttributeAdminRouter(admin.NewAttributeAdminHandler(store))
	optionsOf := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		var resp struct {
			Data struct {
				Attribute struct {
					Options json.RawMessage `json:"options"`
				} `json:"attribute"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v; body: %s", err, rec.Body.String())
		}
		return string(resp.Data.Attribute.Options)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", strings.NewReader(
		`{"code":"genre","label":"Genre","type":"select","options":[" vinyl ",{"value":"film","label":"film","labels":{"PL":" Film PL "}}]}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if got, want := optionsOf(rec), `[{"value":"vinyl"},{"value":"film","labels":{"pl":"Film PL"}}]`; got != want {
		t.Fatalf("create options = %s, want %s", got, want)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/attributes/genre", strings.NewReader(
		`{"label":"Genre","type":"select","options":[{"value":" cd ","labels":{"Pl":"Płyta"}}]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if got, want := optionsOf(rec), `[{"value":"cd","labels":{"pl":"Płyta"}}]`; got != want {
		t.Fatalf("update options = %s, want %s", got, want)
	}
}
