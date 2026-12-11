package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// fakeStoreCopier records the copy call (PR-1986).
type fakeStoreCopier struct {
	sourceID string
	target   *store.Store
	err      error
	calls    int
}

func (f *fakeStoreCopier) CopySettings(_ context.Context, sourceID string, target *store.Store) error {
	f.calls++
	f.sourceID = sourceID
	f.target = target
	return f.err
}

func copySourceRepo() *mockStoreAdminRepo {
	now := time.Now()
	return &mockStoreAdminRepo{
		findByIDFn: func(_ context.Context, id string) (*store.Store, error) {
			if id != "s-1" {
				return nil, nil
			}
			return store.NewStoreFromDB("s-1", "pl", "Poland", "PLN", "PL", "pl", "shop.pl", true, now, now), nil
		},
	}
}

func postStoreCopy(t *testing.T, copier *fakeStoreCopier, sourceID, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := admin.NewStoreAdminHandler(copySourceRepo(), storeAdminBus())
	h.SetCopier(copier)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/admin/stores/{id}/copy", h.Copy())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/stores/"+sourceID+"/copy", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestStoreAdmin_Copy_OK(t *testing.T) {
	copier := &fakeStoreCopier{}
	rec := postStoreCopy(t, copier, "s-1", `{"code":"pl-b2b","name":"Poland B2B"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	if copier.calls != 1 || copier.sourceID != "s-1" {
		t.Fatalf("copier calls=%d source=%q", copier.calls, copier.sourceID)
	}
	got := copier.target
	if got.ID == "" || got.ID == "s-1" {
		t.Fatalf("target id = %q, want a new id", got.ID)
	}
	if got.Code != "pl-b2b" || got.Name != "Poland B2B" {
		t.Fatalf("code/name = %q/%q", got.Code, got.Name)
	}
	if got.Currency != "PLN" || got.Country != "PL" || got.Language != "pl" {
		t.Fatalf("currency/country/language = %s/%s/%s, want source values", got.Currency, got.Country, got.Language)
	}
	if got.Domain != "" || got.IsDefault {
		t.Fatalf("domain=%q default=%v, want blank and not default", got.Domain, got.IsDefault)
	}
	var envelope struct {
		Data struct {
			Store struct {
				ID   string `json:"id"`
				Code string `json:"code"`
			} `json:"store"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if envelope.Data.Store.ID != got.ID || envelope.Data.Store.Code != "pl-b2b" {
		t.Fatalf("response store = %+v", envelope.Data.Store)
	}
}

func TestStoreAdmin_Copy_BlankNameKeepsSourceName(t *testing.T) {
	copier := &fakeStoreCopier{}
	rec := postStoreCopy(t, copier, "s-1", `{"code":"pl2","name":"  "}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if copier.target.Name != "Poland" {
		t.Fatalf("name = %q, want source name", copier.target.Name)
	}
}

func TestStoreAdmin_Copy_CodeRequired(t *testing.T) {
	copier := &fakeStoreCopier{}
	rec := postStoreCopy(t, copier, "s-1", `{"code":"  ","name":"X"}`)
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want validation error", rec.Code)
	}
	if copier.calls != 0 {
		t.Fatal("copier must not run without a code")
	}
}

func TestStoreAdmin_Copy_SourceNotFound(t *testing.T) {
	copier := &fakeStoreCopier{}
	rec := postStoreCopy(t, copier, "missing", `{"code":"x1"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if copier.calls != 0 {
		t.Fatal("copier must not run for an unknown source")
	}
}

func TestStoreAdmin_Copy_CodeConflict(t *testing.T) {
	copier := &fakeStoreCopier{err: apperror.Conflict("store with this code already exists")}
	rec := postStoreCopy(t, copier, "s-1", `{"code":"pl"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
}

func TestStoreAdmin_Copy_InvalidBody(t *testing.T) {
	copier := &fakeStoreCopier{}
	rec := postStoreCopy(t, copier, "s-1", `{`)
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want validation error", rec.Code)
	}
}
