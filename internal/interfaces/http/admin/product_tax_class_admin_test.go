package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

// PR-1913e: a product's own tax class; "" or omitted = shop default.
func TestProductAdminHandler_CreateTaxClass(t *testing.T) {
	var created *catalog.Product
	repo := &mockAdminProductRepo{createFn: func(_ context.Context, p *catalog.Product) error { created = p; return nil }}
	router := newAdminRouter(admin.NewProductAdminHandler(repo, testAdminBus()))
	post := func(body map[string]interface{}) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/products", jsonBody(t, body)))
		return rec
	}
	if rec := post(map[string]interface{}{"name": "Book", "slug": "book", "tax_class": " Reduced"}); rec.Code != http.StatusCreated || created.TaxClass != "reduced" {
		t.Fatalf("reduced: status %d class %q %s", rec.Code, created.TaxClass, rec.Body.String())
	}
	if rec := post(map[string]interface{}{"name": "Pen", "slug": "pen"}); rec.Code != http.StatusCreated || created.TaxClass != "" {
		t.Fatalf("omitted: status %d class %q", rec.Code, created.TaxClass)
	}
	created = nil
	rec := post(map[string]interface{}{"name": "Bad", "slug": "bad", "tax_class": "23%"})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "tax class") || created != nil {
		t.Fatalf("bad class: status %d %s", rec.Code, rec.Body.String())
	}
}

func TestProductAdminHandler_UpdateTaxClass(t *testing.T) {
	existing := &catalog.Product{
		ID: "p1", Name: "Book", Slug: "book", Status: catalog.StatusDraft, Type: catalog.TypeSimple,
		VisibilityModes: catalog.DefaultVisibilityAxes(), Attributes: map[string]interface{}{},
		HasWeight: true, TaxClass: "reduced",
	}
	var updated *catalog.Product
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) { cp := *existing; return &cp, nil },
		updateFn:   func(_ context.Context, p *catalog.Product) error { updated = p; return nil },
	}
	router := newAdminRouter(admin.NewProductAdminHandler(repo, testAdminBus()).WithTxStarter(adminFakeTxDBConn()))
	put := func(body map[string]interface{}) int {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/products/p1", jsonBody(t, body)))
		return rec.Code
	}
	if code := put(map[string]interface{}{"name": "Novel"}); code != http.StatusOK || updated.TaxClass != "reduced" {
		t.Fatalf("omitted must keep: code %d class %q", code, updated.TaxClass)
	}
	if code := put(map[string]interface{}{"tax_class": ""}); code != http.StatusOK || updated.TaxClass != "" {
		t.Fatalf("clear: code %d class %q", code, updated.TaxClass)
	}
	updated = nil
	if code := put(map[string]interface{}{"tax_class": "luxury"}); code != http.StatusUnprocessableEntity || updated != nil {
		t.Fatalf("bad: code %d", code)
	}
}
