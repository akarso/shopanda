package admin_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type stubAttributeGroups struct {
	groups []catalog.AttributeGroup
	err    error
	calls  int
}

func (s *stubAttributeGroups) ListGroups(context.Context) ([]catalog.AttributeGroup, error) {
	s.calls++
	return s.groups, s.err
}

func testAttributeGroups() *stubAttributeGroups {
	return &stubAttributeGroups{groups: []catalog.AttributeGroup{
		{Code: "basic", Label: "Basic"},
		{Code: "apparel", Label: "Apparel", PerProduct: true},
		{Code: "electronics", Label: "Electronics", PerProduct: true},
	}}
}

// PR-2157: attribute_group on create names a group a product chooses.
func TestProductAdminHandler_CreateAttributeGroup(t *testing.T) {
	var created *catalog.Product
	repo := &mockAdminProductRepo{createFn: func(_ context.Context, p *catalog.Product) error { created = p; return nil }}
	router := newAdminRouter(admin.NewProductAdminHandler(repo, testAdminBus()).WithAttributeGroups(testAttributeGroups()))
	post := func(body map[string]interface{}) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/products", jsonBody(t, body)))
		return rec
	}
	if rec := post(map[string]interface{}{"name": "Shirt", "slug": "shirt", "attribute_group": " apparel "}); rec.Code != http.StatusCreated || created.AttributeGroup != "apparel" {
		t.Fatalf("apparel: status %d group %q %s", rec.Code, created.AttributeGroup, rec.Body.String())
	}
	if rec := post(map[string]interface{}{"name": "Pen", "slug": "pen"}); rec.Code != http.StatusCreated || created.AttributeGroup != "" {
		t.Fatalf("omitted: status %d group %q", rec.Code, created.AttributeGroup)
	}
	for code, want := range map[string]string{
		"basic": `attribute group \"basic\" is on every product`,
		"nope":  `attribute group \"nope\" does not exist`,
	} {
		created = nil
		rec := post(map[string]interface{}{"name": "Bad", "slug": "bad", "attribute_group": code})
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), want) || created != nil {
			t.Fatalf("%s: status %d %s", code, rec.Code, rec.Body.String())
		}
	}
}

func TestProductAdminHandler_UpdateAttributeGroup(t *testing.T) {
	existing := &catalog.Product{
		ID: "p1", Name: "Shirt", Slug: "shirt", Status: catalog.StatusDraft, Type: catalog.TypeSimple,
		VisibilityModes: catalog.DefaultVisibilityAxes(), Attributes: map[string]interface{}{"voltage": "230V"},
		HasWeight: true, AttributeGroup: "retired",
	}
	var updated *catalog.Product
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) { cp := *existing; return &cp, nil },
		updateFn:   func(_ context.Context, p *catalog.Product) error { updated = p; return nil },
	}
	groups := testAttributeGroups()
	router := newAdminRouter(admin.NewProductAdminHandler(repo, testAdminBus()).WithTxStarter(adminFakeTxDBConn()).WithAttributeGroups(groups))
	put := func(body map[string]interface{}) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/products/p1", jsonBody(t, body)))
		return rec
	}
	if rec := put(map[string]interface{}{"name": "Tee"}); rec.Code != http.StatusOK || updated.AttributeGroup != "retired" {
		t.Fatalf("omitted must keep: %d %q", rec.Code, updated.AttributeGroup)
	}
	// The group the product has is kept as sent, though it no longer exists.
	if rec := put(map[string]interface{}{"attribute_group": "retired"}); rec.Code != http.StatusOK || updated.AttributeGroup != "retired" || groups.calls != 0 {
		t.Fatalf("unchanged code: %d %q calls %d", rec.Code, updated.AttributeGroup, groups.calls)
	}
	if rec := put(map[string]interface{}{"attribute_group": "electronics"}); rec.Code != http.StatusOK || updated.AttributeGroup != "electronics" {
		t.Fatalf("electronics: %d %q %s", rec.Code, updated.AttributeGroup, rec.Body.String())
	}
	if updated.Attributes["voltage"] != "230V" {
		t.Fatalf("attributes must be kept: %v", updated.Attributes)
	}
	if rec := put(map[string]interface{}{"attribute_group": " "}); rec.Code != http.StatusOK || updated.AttributeGroup != "" {
		t.Fatalf("clear: %d %q", rec.Code, updated.AttributeGroup)
	}
	updated = nil
	if rec := put(map[string]interface{}{"attribute_group": "basic"}); rec.Code != http.StatusUnprocessableEntity || updated != nil {
		t.Fatalf("on every product: %d", rec.Code)
	}
	groups.err = errors.New("config down")
	if rec := put(map[string]interface{}{"attribute_group": "apparel"}); rec.Code != http.StatusInternalServerError || updated != nil {
		t.Fatalf("list failure: %d", rec.Code)
	}
}

// Without the groups wired, a change of group is refused; leaving it as it
// is still saves.
func TestProductAdminHandler_AttributeGroupNotWired(t *testing.T) {
	existing := &catalog.Product{
		ID: "p1", Name: "Shirt", Slug: "shirt", Status: catalog.StatusDraft, Type: catalog.TypeSimple,
		VisibilityModes: catalog.DefaultVisibilityAxes(), Attributes: map[string]interface{}{}, HasWeight: true,
	}
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) { cp := *existing; return &cp, nil },
		updateFn:   func(_ context.Context, p *catalog.Product) error { return nil },
	}
	router := newAdminRouter(admin.NewProductAdminHandler(repo, testAdminBus()).WithTxStarter(adminFakeTxDBConn()))
	for body, want := range map[string]int{
		`{"attribute_group":"apparel"}`: http.StatusInternalServerError,
		`{"attribute_group":""}`:        http.StatusOK,
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/products/p1", strings.NewReader(body)))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
}
