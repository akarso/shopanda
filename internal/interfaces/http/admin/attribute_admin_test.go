package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	domainAdmin "github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

type mockConfigRepoForAttrAdmin struct {
	store map[string]interface{}
}

func newMockConfigRepoForAttrAdmin() *mockConfigRepoForAttrAdmin {
	return &mockConfigRepoForAttrAdmin{store: make(map[string]interface{})}
}

func (m *mockConfigRepoForAttrAdmin) Get(_ context.Context, key string) (interface{}, error) {
	return m.store[key], nil
}

func (m *mockConfigRepoForAttrAdmin) Set(_ context.Context, key string, value interface{}) error {
	m.store[key] = value
	return nil
}

func (m *mockConfigRepoForAttrAdmin) SetMany(_ context.Context, entries map[string]interface{}) error {
	for key, value := range entries {
		m.store[key] = value
	}
	return nil
}

func (m *mockConfigRepoForAttrAdmin) Delete(_ context.Context, key string) error {
	delete(m.store, key)
	return nil
}

func (m *mockConfigRepoForAttrAdmin) All(_ context.Context) ([]config.Entry, error) {
	entries := make([]config.Entry, 0, len(m.store))
	for key, value := range m.store {
		entries = append(entries, config.Entry{Key: key, Value: value})
	}
	return entries, nil
}

func newAttributeAdminRouter(h *admin.AttributeAdminHandler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/attributes", h.ListAttributes())
	mux.HandleFunc("GET /api/v1/admin/attribute-languages", h.OptionLanguages())
	mux.HandleFunc("GET /api/v1/admin/attributes/{code}", h.GetAttribute())
	mux.HandleFunc("POST /api/v1/admin/attributes", h.CreateAttribute())
	mux.HandleFunc("PUT /api/v1/admin/attributes/{code}", h.UpdateAttribute())
	mux.HandleFunc("DELETE /api/v1/admin/attributes/{code}", h.DeleteAttribute())
	mux.HandleFunc("GET /api/v1/admin/attribute-groups", h.ListGroups())
	mux.HandleFunc("GET /api/v1/admin/attribute-groups/{code}", h.GetGroup())
	mux.HandleFunc("POST /api/v1/admin/attribute-groups", h.CreateGroup())
	mux.HandleFunc("PUT /api/v1/admin/attribute-groups/{code}", h.UpdateGroup())
	mux.HandleFunc("DELETE /api/v1/admin/attribute-groups/{code}", h.DeleteGroup())
	return mux
}

func attributeBody(t *testing.T, payload map[string]interface{}) *bytes.Buffer {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return bytes.NewBuffer(raw)
}

func TestAttributeAdminHandler_CreateAndGet(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":  "material",
		"label": "Material",
		"type":  "text",
	}))
	newAttributeAdminRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/admin/attributes/material", nil)
	newAttributeAdminRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Attribute struct {
				Code  string `json:"code"`
				Label string `json:"label"`
			} `json:"attribute"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Data.Attribute.Code != "material" || resp.Data.Attribute.Label != "Material" {
		t.Fatalf("attribute = %+v", resp.Data.Attribute)
	}
}

func TestAttributeAdminHandler_CreateWithDiscoveryFlags(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":                   "color",
		"label":                  "Color",
		"type":                   "select",
		"options":                []string{"red", "blue"},
		"use_in_advanced_search": true,
		"use_in_layered_nav":     true,
		"use_in_promo_rules":     false,
	}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/admin/attributes/color", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Attribute struct {
				UseInAdvancedSearch bool `json:"use_in_advanced_search"`
				UseInLayeredNav     bool `json:"use_in_layered_nav"`
				UseInPromoRules     bool `json:"use_in_promo_rules"`
			} `json:"attribute"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.Data.Attribute.UseInAdvancedSearch || !resp.Data.Attribute.UseInLayeredNav || resp.Data.Attribute.UseInPromoRules {
		t.Fatalf("attribute flags = %+v", resp.Data.Attribute)
	}
}

type recordingFacetSyncer struct {
	calls int
}

func (r *recordingFacetSyncer) Sync(context.Context) error {
	r.calls++
	return nil
}

type failingFacetSyncer struct {
	err error
}

func (f *failingFacetSyncer) Sync(context.Context) error {
	return f.err
}

func TestAttributeAdminHandler_CreateSyncsDiscoveryFacets(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	syncer := &recordingFacetSyncer{}
	h := admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(syncer)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":               "color",
		"label":              "Color",
		"type":               "text",
		"use_in_layered_nav": true,
	}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if syncer.calls != 1 {
		t.Fatalf("sync calls = %d, want 1", syncer.calls)
	}
}

func TestAttributeAdminHandler_UpdateClearsDiscoveryFlagsSyncsFacets(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	syncer := &recordingFacetSyncer{}
	h := admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(syncer)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":               "color",
		"label":              "Color",
		"type":               "text",
		"use_in_layered_nav": true,
	})))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/attributes/color", attributeBody(t, map[string]interface{}{
		"label":              "Color",
		"type":               "text",
		"use_in_layered_nav": false,
	})))
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if syncer.calls != 2 {
		t.Fatalf("sync calls = %d, want 2", syncer.calls)
	}
}

func TestAttributeAdminHandler_DeleteSyncsDiscoveryFacets(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	syncer := &recordingFacetSyncer{}
	h := admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(syncer)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":               "color",
		"label":              "Color",
		"type":               "text",
		"use_in_layered_nav": true,
	})))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/v1/admin/attributes/color", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if syncer.calls != 2 {
		t.Fatalf("sync calls = %d, want 2", syncer.calls)
	}
}

func TestAttributeAdminHandler_DeleteNotFoundRetriesFacetSync(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	failing := &failingFacetSyncer{err: errors.New("meili down")}
	h := admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(failing)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":               "color",
		"label":              "Color",
		"type":               "text",
		"use_in_layered_nav": true,
	})))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("create status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/v1/admin/attributes/color", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("first delete status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}

	recording := &recordingFacetSyncer{}
	h = admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(recording)
	router = newAttributeAdminRouter(h)

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/v1/admin/attributes/color", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("retry delete status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if recording.calls != 1 {
		t.Fatalf("sync calls = %d, want 1 on not-found delete retry", recording.calls)
	}
}

func TestAttributeAdminHandler_DeleteNotFoundReturns404WhenSyncFails(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	syncer := &failingFacetSyncer{err: errors.New("meili down")}
	h := admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(syncer)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/v1/admin/attributes/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestAttributeAdminHandler_SyncFailureReturnsInternalError(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	syncer := &failingFacetSyncer{err: errors.New("meili down")}
	h := admin.NewAttributeAdminHandler(store).WithDiscoveryFacetSync(syncer)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code":               "color",
		"label":              "Color",
		"type":               "text",
		"use_in_layered_nav": true,
	})))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("create status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/attributes/color", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want %d; attribute should persist after sync failure", rec.Code, http.StatusOK)
	}
}

func TestAttributeAdminHandler_CreateDuplicateRejected(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)
	router := newAttributeAdminRouter(h)
	payload := attributeBody(t, map[string]interface{}{
		"code": "color", "label": "Color", "type": "text",
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", payload))
	if rec.Code != http.StatusCreated {
		t.Fatalf("first create status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code": "color", "label": "Colour", "type": "text",
	})))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want %d; body: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

// PR-1993: a select may be created before its options are known (seeded
// Brand). With no options it accepts no value until the merchant adds some.
func TestAttributeAdminHandler_CreateSelectWithoutOptionsAllowed(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code": "size", "label": "Size", "type": "select",
	}))
	newAttributeAdminRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body.String())
	}
}

func TestAttributeAdminHandler_CreateGroupRequiresKnownAttributes(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/attribute-groups", attributeBody(t, map[string]interface{}{
		"code": "apparel", "label": "Apparel", "attributes": []string{"missing"},
	}))
	newAttributeAdminRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body: %s", rec.Code, rec.Body.String())
	}
}

func TestAttributeAdminHandler_GroupLifecycle(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)
	router := newAttributeAdminRouter(h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attributes", attributeBody(t, map[string]interface{}{
		"code": "color", "label": "Color", "type": "select", "options": []string{"red"},
	})))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create attribute status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attribute-groups", attributeBody(t, map[string]interface{}{
		"code": "apparel", "label": "Apparel", "attributes": []string{"color"},
	})))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group status = %d; body: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/attributes?group=apparel", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list by group status = %d", rec.Code)
	}
	var listResp struct {
		Data struct {
			Attributes []struct {
				Code string `json:"code"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Data.Attributes) != 1 || listResp.Data.Attributes[0].Code != "color" {
		t.Fatalf("filtered attributes = %+v", listResp.Data.Attributes)
	}
}

func TestAttributeAdminHandler_ForbiddenWithoutCategoriesPermission(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	h := admin.NewAttributeAdminHandler(store)
	requireCategoriesRead := admin.RequirePermission(rbac.CategoriesRead)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/attributes", requireCategoriesRead(h.ListAttributes()))

	rec := httptest.NewRecorder()
	req := testhelper.CustomerRequest(httptest.NewRequest("GET", "/api/v1/admin/attributes", nil), "cust-1")
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestSchemaHandler_ProductFormIncludesAttributes(t *testing.T) {
	repo := newMockConfigRepoForAttrAdmin()
	store := adminApp.NewAttributeStore(repo)
	ctx := context.Background()
	if err := store.CreateAttribute(ctx, catalog.Attribute{
		Code: "fabric", Label: "Fabric", Type: catalog.AttributeTypeText,
	}); err != nil {
		t.Fatalf("CreateAttribute: %v", err)
	}

	registry := domainAdmin.NewRegistry()
	adminApp.RegisterProductSchemas(registry)
	handler := admin.NewSchemaHandler(registry, store)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/forms/{name}", handler.GetForm())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/admin/forms/product.form", nil)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"name":"fabric"`)) {
		t.Fatalf("expected fabric field in schema, body: %s", rec.Body.String())
	}
}

// PR-1993: attribute fields carry their group so the product form can show
// one section per group, in the group's own order, with ungrouped fields last.
func TestSchemaHandler_ProductFormGroupsAttributeFields(t *testing.T) {
	repo := newMockConfigRepoForAttrAdmin()
	store := adminApp.NewAttributeStore(repo)
	ctx := context.Background()
	for _, a := range []catalog.Attribute{
		{Code: "fabric", Label: "Fabric", Type: catalog.AttributeTypeText},
		{Code: "mpn", Label: "MPN", Type: catalog.AttributeTypeText},
		{Code: "brand", Label: "Brand", Type: catalog.AttributeTypeSelect},
	} {
		if err := store.CreateAttribute(ctx, a); err != nil {
			t.Fatalf("CreateAttribute %s: %v", a.Code, err)
		}
	}
	if err := store.CreateGroup(ctx, catalog.AttributeGroup{
		Code: "basic", Label: "Basic", Attributes: []string{"mpn", "brand"}, Hidden: true,
	}); err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}

	registry := domainAdmin.NewRegistry()
	adminApp.RegisterProductSchemas(registry)
	handler := admin.NewSchemaHandler(registry, store)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/forms/{name}", handler.GetForm())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/forms/product.form", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Data struct {
			Form struct {
				Fields []struct {
					Name string                 `json:"name"`
					Meta map[string]interface{} `json:"meta"`
				} `json:"fields"`
			} `json:"form"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	var attrFields []string
	metaByName := map[string]map[string]interface{}{}
	for _, f := range envelope.Data.Form.Fields {
		if f.Meta["attribute"] == true {
			attrFields = append(attrFields, f.Name)
			metaByName[f.Name] = f.Meta
		}
	}
	if got := strings.Join(attrFields, ","); got != "mpn,brand,fabric" {
		t.Fatalf("attribute field order = %q, want mpn,brand,fabric", got)
	}
	if metaByName["mpn"]["attribute_group"] != "basic" || metaByName["mpn"]["attribute_group_label"] != "Basic" || metaByName["mpn"]["attribute_group_hidden"] != true {
		t.Fatalf("mpn meta = %#v", metaByName["mpn"])
	}
	if _, ok := metaByName["fabric"]["attribute_group"]; ok {
		t.Fatalf("ungrouped fabric must have no group, meta = %#v", metaByName["fabric"])
	}
}

// PR-1993: the merchant can hide a group on the product form.
func TestAttributeAdminHandler_GroupHiddenRoundTrip(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	router := newAttributeAdminRouter(admin.NewAttributeAdminHandler(store))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/attribute-groups", attributeBody(t, map[string]interface{}{
		"code": "basic", "label": "Basic", "attributes": []string{},
	})))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group status = %d; body: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/attribute-groups/basic", attributeBody(t, map[string]interface{}{
		"label": "Basic", "attributes": []string{}, "hidden": true,
	})))
	if rec.Code != http.StatusOK {
		t.Fatalf("update group status = %d; body: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/attribute-groups/basic", nil))
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"hidden":true`)) {
		t.Fatalf("hidden flag not returned: %s", rec.Body.String())
	}
}

// PR-2157: "On every product" off = per_product; the API stores and returns
// it, and an update without it puts the group back on every product.
func TestAttributeAdminHandler_GroupPerProductRoundTrip(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepoForAttrAdmin())
	router := newAttributeAdminRouter(admin.NewAttributeAdminHandler(store))
	do := func(method, path string, body map[string]interface{}) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		var req *http.Request
		if body == nil {
			req = httptest.NewRequest(method, path, nil)
		} else {
			req = httptest.NewRequest(method, path, attributeBody(t, body))
		}
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("POST", "/api/v1/admin/attribute-groups", map[string]interface{}{"code": "apparel", "label": "Apparel", "attributes": []string{}, "per_product": true}); rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(`"per_product":true`)) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if g, err := store.GetGroup(context.Background(), "apparel"); err != nil || !g.PerProduct {
		t.Fatalf("stored: %+v %v", g, err)
	}
	if rec := do("GET", "/api/v1/admin/attribute-groups", nil); !bytes.Contains(rec.Body.Bytes(), []byte(`"per_product":true`)) {
		t.Fatalf("list: %s", rec.Body.String())
	}
	if rec := do("PUT", "/api/v1/admin/attribute-groups/apparel", map[string]interface{}{"label": "Apparel", "attributes": []string{}}); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"per_product":false`)) {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/v1/admin/attribute-groups/apparel", map[string]interface{}{"label": "Apparel", "attributes": []string{}, "per_product": true}); rec.Code != http.StatusOK {
		t.Fatalf("update back: %d", rec.Code)
	}
	if g, _ := store.GetGroup(context.Background(), "apparel"); !g.PerProduct {
		t.Fatal("update must store per_product")
	}
}

// PR-2157: the groups on every product come first, then the groups a
// product chooses; an attribute in both shows under the one on every
// product; per-product meta marks the chosen kind.
func TestSchemaHandler_ProductFormPerProductGroupsLast(t *testing.T) {
	repo := newMockConfigRepoForAttrAdmin()
	store := adminApp.NewAttributeStore(repo)
	ctx := context.Background()
	for _, code := range []string{"size", "ean", "voltage", "warranty"} {
		if err := store.CreateAttribute(ctx, catalog.Attribute{Code: code, Label: code, Type: catalog.AttributeTypeText}); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []catalog.AttributeGroup{
		{Code: "apparel", Label: "Apparel", Attributes: []string{"size", "warranty"}, PerProduct: true},
		{Code: "basic", Label: "Basic", Attributes: []string{"ean", "warranty"}},
		{Code: "electronics", Label: "Electronics", Attributes: []string{"voltage"}, PerProduct: true},
	} {
		if err := store.CreateGroup(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	registry := domainAdmin.NewRegistry()
	adminApp.RegisterProductSchemas(registry)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/forms/{name}", admin.NewSchemaHandler(registry, store).GetForm())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/forms/product.form", nil))
	var envelope struct {
		Data struct {
			Form struct {
				Fields []struct {
					Name string                 `json:"name"`
					Meta map[string]interface{} `json:"meta"`
				} `json:"fields"`
			} `json:"form"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range envelope.Data.Form.Fields {
		if f.Meta["attribute"] == true {
			got = append(got, f.Name+":"+fmt.Sprint(f.Meta["attribute_group"])+":"+fmt.Sprint(f.Meta["attribute_group_per_product"]))
		}
	}
	want := "ean:basic:false,warranty:basic:false,size:apparel:true,voltage:electronics:true"
	if strings.Join(got, ",") != want {
		t.Fatalf("fields = %s, want %s", strings.Join(got, ","), want)
	}
}
