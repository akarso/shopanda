package admin_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type relationsMemRepo struct {
	rows map[catalog.RelationKind]map[string][]string
}

func (m *relationsMemRepo) ListRelated(_ context.Context, id string, kind catalog.RelationKind) ([]string, error) {
	return append([]string{}, m.rows[kind][id]...), nil
}

func (m *relationsMemRepo) ListRelatedForProducts(context.Context, []string, catalog.RelationKind) (map[string][]string, error) {
	return map[string][]string{}, nil
}

func (m *relationsMemRepo) ReplaceRelated(_ context.Context, id string, kind catalog.RelationKind, ids []string) error {
	m.rows[kind][id] = append([]string{}, ids...)
	return nil
}

type relationsProducts map[string]*catalog.Product

func (m relationsProducts) ListByIDs(_ context.Context, ids []string) (map[string]*catalog.Product, error) {
	out := map[string]*catalog.Product{}
	for _, id := range ids {
		if p, ok := m[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func newRelationsHandler(t *testing.T) (*admin.ProductRelationsAdminHandler, *relationsMemRepo, *[]string) {
	t.Helper()
	repo := &relationsMemRepo{rows: map[catalog.RelationKind]map[string][]string{
		catalog.RelationUpsell: {}, catalog.RelationCrossSell: {},
	}}
	products := relationsProducts{
		"main": {ID: "main", Name: "Main", Slug: "main", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		"a":    {ID: "a", Name: "Alpha", Slug: "alpha", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		"b":    {ID: "b", Name: "Beta", Slug: "beta", Type: catalog.TypeSimple, Status: catalog.StatusDraft},
	}
	bus := event.NewBus(logger.NewWithWriter(io.Discard, "error"))
	var published []string
	bus.On(catalog.EventProductUpdated, func(_ context.Context, evt event.Event) error {
		published = append(published, evt.Data.(catalog.ProductUpdatedData).ProductID)
		return nil
	})
	svc := catalogapp.NewProductRelations(repo, products, nil)
	h := admin.NewProductRelationsAdminHandler(svc, products, bus, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))
	return h, repo, &published
}

func TestProductRelationsAdmin_PutThenGet(t *testing.T) {
	h, repo, published := newRelationsHandler(t)

	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/main/relations", strings.NewReader(`{"upsell":["b","a"],"cross_sell":["a"]}`))
	req.SetPathValue("id", "main")
	rec := httptest.NewRecorder()
	h.Put().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status %d: %s", rec.Code, rec.Body.String())
	}
	if got := repo.rows[catalog.RelationUpsell]["main"]; len(got) != 2 || got[0] != "b" {
		t.Fatalf("stored upsell %v", got)
	}
	if len(*published) != 1 || (*published)[0] != "main" {
		t.Fatalf("product.updated published for %v, want [main]", *published)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/main/relations", nil)
	req.SetPathValue("id", "main")
	rec = httptest.NewRecorder()
	h.Get().ServeHTTP(rec, req)
	var body struct {
		Data struct {
			Upsell []struct {
				ID, Name, Slug, Status string
			} `json:"upsell"`
			CrossSell []struct{ ID string } `json:"cross_sell"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Upsell) != 2 || body.Data.Upsell[0].Name != "Beta" || body.Data.Upsell[0].Status != "draft" || len(body.Data.CrossSell) != 1 {
		t.Fatalf("GET body %s", rec.Body.String())
	}
}

func TestProductRelationsAdmin_PutRejectsSelfAndKeepsOtherKind(t *testing.T) {
	h, repo, published := newRelationsHandler(t)
	repo.rows[catalog.RelationCrossSell]["main"] = []string{"a"}

	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/main/relations", strings.NewReader(`{"upsell":["main"]}`))
	req.SetPathValue("id", "main")
	rec := httptest.NewRecorder()
	h.Put().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("self link: status %d, want 422", rec.Code)
	}
	if len(*published) != 0 {
		t.Fatal("no event on failure")
	}

	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/main/relations", strings.NewReader(`{"upsell":["a"]}`))
	req.SetPathValue("id", "main")
	rec = httptest.NewRecorder()
	h.Put().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(repo.rows[catalog.RelationCrossSell]["main"]) != 1 {
		t.Fatalf("omitted kind must stay: status %d cross_sell %v", rec.Code, repo.rows[catalog.RelationCrossSell]["main"])
	}
}

func TestConfigAdmin_UpsellCrossSellSwitches(t *testing.T) {
	repo := newMockConfigRepo()
	h := testConfigAdminHandler(repo, func(context.Context, admin.SMTPTestConfig, string) error { return nil })
	rec := httptest.NewRecorder()
	h.Get().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/config?group=marketing", nil))
	var envelope struct {
		Data struct {
			Entries map[string]interface{} `json:"entries"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"marketing.upsell.enabled", "marketing.cross_sell.enabled"} {
		if envelope.Data.Entries[key] != true {
			t.Fatalf("%s default = %v, want true", key, envelope.Data.Entries[key])
		}
	}
	rec = httptest.NewRecorder()
	h.Update().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/config", strings.NewReader(`{"entries":{"marketing.upsell.enabled":false,"marketing.cross_sell.enabled":"off"}}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-boolean cross_sell: status %d, want 422", rec.Code)
	}
}
