package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/siteidentity"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type siteMemRepo struct {
	row *store.SiteIdentity
}

func (m *siteMemRepo) Get(context.Context, string) (*store.SiteIdentity, error) {
	if m.row == nil {
		return nil, nil
	}
	cp := *m.row
	return &cp, nil
}
func (m *siteMemRepo) Save(_ context.Context, id store.SiteIdentity) error {
	cp := id
	m.row = &cp
	return nil
}
func (m *siteMemRepo) Mutate(_ context.Context, _ string, fn func(*store.SiteIdentity) (store.SiteIdentity, error)) (store.SiteIdentity, error) {
	var cur *store.SiteIdentity
	if m.row != nil {
		cp := *m.row
		cur = &cp
	}
	next, err := fn(cur)
	if err != nil {
		return store.SiteIdentity{}, err
	}
	cp := next
	m.row = &cp
	return next, nil
}

type siteMemStores struct{ id string }

func (m siteMemStores) FindByID(_ context.Context, id string) (*store.Store, error) {
	if id != m.id {
		return nil, nil
	}
	return &store.Store{ID: m.id, Name: "Test"}, nil
}
func (m siteMemStores) FindByCode(context.Context, string) (*store.Store, error)   { return nil, nil }
func (m siteMemStores) FindByDomain(context.Context, string) (*store.Store, error) { return nil, nil }
func (m siteMemStores) FindDefault(context.Context) (*store.Store, error)          { return nil, nil }
func (m siteMemStores) FindAll(context.Context) ([]store.Store, error)             { return nil, nil }
func (m siteMemStores) Create(context.Context, *store.Store) error                 { return nil }
func (m siteMemStores) Update(context.Context, *store.Store) error                 { return nil }

type siteMemAssets struct {
	urls map[string]string
}

func (m siteMemAssets) PublicImageURL(_ context.Context, assetID string) (string, error) {
	u, ok := m.urls[assetID]
	if !ok {
		return "", apperror.Validation("media asset not found")
	}
	return u, nil
}

func TestSiteIdentityAdmin_GetPut(t *testing.T) {
	repo := &siteMemRepo{}
	svc := siteidentity.NewService(repo, siteMemStores{id: "store-1"}, siteMemAssets{
		urls: map[string]string{"a1": "https://cdn.example/a1.png"},
	})
	h := admin.NewSiteIdentityAdminHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/site-identity", nil)
	req = req.WithContext((&adminapp.AdminContext{StoreID: "store-1"}).WithContext(req.Context()))
	rec := httptest.NewRecorder()
	h.Get()(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status=%d body=%s", rec.Code, rec.Body.String())
	}

	body := map[string]string{
		"title":         "Acme",
		"tagline":       "Tools",
		"logo_media_id": "a1",
	}
	raw, _ := json.Marshal(body)
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/admin/site-identity", bytes.NewReader(raw))
	putReq.Header.Set("Content-Type", "application/json")
	putReq = putReq.WithContext((&adminapp.AdminContext{StoreID: "store-1"}).WithContext(putReq.Context()))
	putRec := httptest.NewRecorder()
	h.Put()(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", putRec.Code, putRec.Body.String())
	}
	var envelope struct {
		Data siteidentity.View `json:"data"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Title != "Acme" || envelope.Data.LogoURL != "https://cdn.example/a1.png" {
		t.Fatalf("data=%+v", envelope.Data)
	}
}

func TestSiteIdentityAdmin_RequiresStoreScope(t *testing.T) {
	svc := siteidentity.NewService(&siteMemRepo{}, siteMemStores{id: "store-1"}, siteMemAssets{})
	h := admin.NewSiteIdentityAdminHandler(svc)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/site-identity", nil)
	rec := httptest.NewRecorder()
	h.Get()(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatal("expected validation without store scope")
	}
}
