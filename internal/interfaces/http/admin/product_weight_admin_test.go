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

// PR-1992: "this item has weight" defaults by type; weight is kg in, grams stored.
func TestProductAdminHandler_CreateWeightDefaults(t *testing.T) {
	var created *catalog.Product
	repo := &mockAdminProductRepo{createFn: func(_ context.Context, p *catalog.Product) error { created = p; return nil }}
	router := newAdminRouter(admin.NewProductAdminHandler(repo, testAdminBus()))

	post := func(body map[string]interface{}) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/admin/products", jsonBody(t, body)))
		return rec
	}
	if rec := post(map[string]interface{}{"name": "Box", "slug": "box", "weight": "1,25"}); rec.Code != http.StatusCreated {
		t.Fatalf("simple: status %d %s", rec.Code, rec.Body.String())
	}
	if !created.HasWeight || created.WeightGrams == nil || *created.WeightGrams != 1250 {
		t.Fatalf("simple: has_weight=%v weight=%v, want true/1250", created.HasWeight, created.WeightGrams)
	}
	if rec := post(map[string]interface{}{"name": "Ebook", "slug": "ebook", "type": "virtual"}); rec.Code != http.StatusCreated {
		t.Fatalf("virtual: status %d %s", rec.Code, rec.Body.String())
	}
	if created.HasWeight || created.WeightGrams != nil {
		t.Fatalf("virtual: has_weight=%v weight=%v, want false/nil", created.HasWeight, created.WeightGrams)
	}
	if rec := post(map[string]interface{}{"name": "Card", "slug": "card", "has_weight": false}); rec.Code != http.StatusCreated || created.HasWeight {
		t.Fatalf("explicit has_weight=false: status %d has_weight=%v", rec.Code, created.HasWeight)
	}
	rec := post(map[string]interface{}{"name": "Bad", "slug": "bad", "weight": "abc"})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "kilograms") {
		t.Fatalf("bad weight: status %d %s", rec.Code, rec.Body.String())
	}
}

func TestProductAdminHandler_UpdateWeight(t *testing.T) {
	w := int64(800)
	existing := &catalog.Product{
		ID: "p1", Name: "Widget", Slug: "widget", Status: catalog.StatusDraft, Type: catalog.TypeSimple,
		VisibilityModes: catalog.DefaultVisibilityAxes(), Attributes: map[string]interface{}{},
		HasWeight: true, WeightGrams: &w,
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
	if code := put(map[string]interface{}{"name": "Renamed"}); code != http.StatusOK || updated.WeightGrams == nil || *updated.WeightGrams != 800 || !updated.HasWeight {
		t.Fatalf("omitted weight must be kept: code %d %+v", code, updated)
	}
	if code := put(map[string]interface{}{"has_weight": false, "weight": nil}); code != http.StatusOK || updated.HasWeight || updated.WeightGrams != nil {
		t.Fatalf("clear: code %d has_weight=%v weight=%v", code, updated.HasWeight, updated.WeightGrams)
	}
}
