package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
)

type batchAttrDefs struct{}

func (batchAttrDefs) ListAttributes(_ context.Context, _ string) ([]catalog.Attribute, error) {
	return []catalog.Attribute{
		{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect, Options: catalog.AttributeOptionsFromValues("red", "blue")},
		{Code: "weight", Label: "Weight", Type: catalog.AttributeTypeNumber},
	}, nil
}

type batchAttrWriter struct {
	mu       sync.Mutex
	ids      []string
	values   map[string]interface{}
	taxClass *string
	group    *string
}

func (w *batchAttrWriter) SetBatch(_ context.Context, ids []string, change catalog.ProductBatchChange) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ids = ids
	w.values = change.Attributes
	w.taxClass = change.TaxClass
	w.group = change.AttributeGroup
	return nil
}

const (
	batchHTTPID1 = "5d3c0a5e-7f1b-4a0e-9f61-6f0d0c1b2a01"
	batchHTTPID2 = "5d3c0a5e-7f1b-4a0e-9f61-6f0d0c1b2a02"
)

func newBatchAttrRouter(h *admin.ProductBatchAttributesHandler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/products/batch-attributes", h.Attributes())
	mux.HandleFunc("POST /api/v1/admin/products/batch-attributes", h.Apply())
	return mux
}

func TestProductBatchAttributes_Apply_WritesAuditsAndPublishes(t *testing.T) {
	writer := &batchAttrWriter{}
	sink := &auditSink{}
	bus := categoryBus()
	var (
		mu        sync.Mutex
		published []string
		done      = make(chan struct{}, 2)
	)
	bus.OnAsync(catalog.EventProductUpdated, func(_ context.Context, evt event.Event) error {
		data := evt.Data.(catalog.ProductUpdatedData)
		mu.Lock()
		published = append(published, data.ProductID)
		mu.Unlock()
		done <- struct{}{}
		return nil
	})
	h := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, writer), bus, adminapp.NewAuditor(sink))

	body := `{"product_ids":["` + batchHTTPID1 + `","` + batchHTTPID2 + `"],"attributes":{"color":"blue"}}`
	req := httptest.NewRequest("POST", "/api/v1/admin/products/batch-attributes", strings.NewReader(body))
	req = withAdminFullScope(req, "admin-1", "store-eu", "en", "USD")
	rec := httptest.NewRecorder()
	newBatchAttrRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Updated int `json:"updated"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Data.Updated != 2 {
		t.Fatalf("updated = %d (err %v); body %s", resp.Data.Updated, err, rec.Body.String())
	}
	if len(writer.ids) != 2 || writer.values["color"] != "blue" || len(writer.values) != 1 {
		t.Fatalf("writer got ids=%v values=%v", writer.ids, writer.values)
	}
	last := sink.Last(t)
	if last.context["action"] != adminapp.AuditProductBatchAttributes {
		t.Errorf("action = %v, want %v", last.context["action"], adminapp.AuditProductBatchAttributes)
	}
	if last.context["result"] != "success" {
		t.Errorf("result = %v, want success", last.context["result"])
	}
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("product.updated events: got %v, want 2", published)
		}
	}
}

func TestProductBatchAttributes_Apply_RejectsInvalidValue(t *testing.T) {
	writer := &batchAttrWriter{}
	sink := &auditSink{}
	h := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, writer), categoryBus(), adminapp.NewAuditor(sink))

	body := `{"product_ids":["` + batchHTTPID1 + `"],"attributes":{"color":"blue","weight":"heavy"}}`
	req := httptest.NewRequest("POST", "/api/v1/admin/products/batch-attributes", strings.NewReader(body))
	req = withAdminFullScope(req, "admin-1", "store-eu", "en", "USD")
	rec := httptest.NewRecorder()
	newBatchAttrRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if writer.ids != nil {
		t.Fatalf("writer called with %v; want nothing written", writer.ids)
	}
	last := sink.Last(t)
	if last.context["action"] != adminapp.AuditProductBatchAttributes || last.context["result"] != "error" {
		t.Errorf("audit = %v", last.context)
	}
}

func TestProductBatchAttributes_Attributes_ListsDefinitions(t *testing.T) {
	h := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, &batchAttrWriter{}), categoryBus(), adminapp.NewAuditor(&auditSink{}))
	req := httptest.NewRequest("GET", "/api/v1/admin/products/batch-attributes", nil)
	rec := httptest.NewRecorder()
	newBatchAttrRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Attributes []struct {
				Code    string                   `json:"code"`
				Type    string                   `json:"type"`
				Options []map[string]interface{} `json:"options"`
			} `json:"attributes"`
			MaxProducts int `json:"max_products"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data.Attributes) != 2 || resp.Data.Attributes[0].Code != "color" || len(resp.Data.Attributes[0].Options) != 2 {
		t.Fatalf("attributes = %+v", resp.Data.Attributes)
	}
	if resp.Data.MaxProducts != adminapp.MaxBatchAttributeProducts {
		t.Fatalf("max_products = %d", resp.Data.MaxProducts)
	}
}

// PR-1913j: the batch sets the tax class on its own; GET lists the classes;
// an unknown class is refused before anything is written.
func TestProductBatchAttributes_TaxClass(t *testing.T) {
	writer := &batchAttrWriter{}
	sink := &auditSink{}
	h := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, writer), categoryBus(), adminapp.NewAuditor(sink))

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/admin/products/batch-attributes", strings.NewReader(body))
		req = withAdminFullScope(req, "admin-1", "store-eu", "en", "USD")
		rec := httptest.NewRecorder()
		newBatchAttrRouter(h).ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"product_ids":["` + batchHTTPID1 + `"],"tax_class":"Reduced"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if writer.taxClass == nil || *writer.taxClass != "reduced" || len(writer.values) != 0 {
		t.Fatalf("writer got class=%v values=%v", writer.taxClass, writer.values)
	}
	if got := fmt.Sprint(sink.Last(t).context); !strings.Contains(got, "tax_class:Reduced") {
		t.Errorf("audit context %s has no tax_class", got)
	}

	writer.taxClass = nil
	rec = post(`{"product_ids":["` + batchHTTPID1 + `"],"tax_class":"luxury"}`)
	if rec.Code != http.StatusUnprocessableEntity || writer.taxClass != nil {
		t.Fatalf("unknown class: status = %d, writer class %v; body %s", rec.Code, writer.taxClass, rec.Body.String())
	}

	req := httptest.NewRequest("GET", "/api/v1/admin/products/batch-attributes", nil)
	get := httptest.NewRecorder()
	newBatchAttrRouter(h).ServeHTTP(get, req)
	if !strings.Contains(get.Body.String(), `"tax_classes":["standard","reduced","zero","digital"]`) {
		t.Fatalf("GET body: %s", get.Body.String())
	}
}

type batchAttrGroups struct{ err error }

func (g batchAttrGroups) ListGroups(context.Context) ([]catalog.AttributeGroup, error) {
	return []catalog.AttributeGroup{
		{Code: "electronics", Label: "Electronics", PerProduct: true},
		{Code: "basic", Label: "Basic"},
		{Code: "apparel", Label: "Apparel", PerProduct: true},
	}, g.err
}

// PR-2157b: the batch sets or clears the attribute group; GET lists the
// groups a product chooses; a group on every product is refused.
func TestProductBatchAttributes_AttributeGroup(t *testing.T) {
	writer := &batchAttrWriter{}
	sink := &auditSink{}
	h := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, writer).WithGroups(batchAttrGroups{}), categoryBus(), adminapp.NewAuditor(sink))
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/admin/products/batch-attributes", strings.NewReader(body))
		req = withAdminFullScope(req, "admin-1", "store-eu", "en", "USD")
		rec := httptest.NewRecorder()
		newBatchAttrRouter(h).ServeHTTP(rec, req)
		return rec
	}
	rec := post(`{"product_ids":["` + batchHTTPID1 + `"],"attribute_group":" apparel "}`)
	if rec.Code != http.StatusOK || writer.group == nil || *writer.group != "apparel" || writer.taxClass != nil || len(writer.values) != 0 {
		t.Fatalf("set: status %d group %v class %v values %v; %s", rec.Code, writer.group, writer.taxClass, writer.values, rec.Body.String())
	}
	if got := fmt.Sprint(sink.Last(t).context); !strings.Contains(got, "attribute_group: apparel ") {
		t.Errorf("audit context %s has no attribute_group", got)
	}
	rec = post(`{"product_ids":["` + batchHTTPID1 + `"],"attribute_group":""}`)
	if rec.Code != http.StatusOK || writer.group == nil || *writer.group != "" {
		t.Fatalf("clear: status %d group %v", rec.Code, writer.group)
	}
	rec = post(`{"product_ids":["` + batchHTTPID1 + `"],"attributes":{"color":"red"}}`)
	if rec.Code != http.StatusOK || writer.group != nil {
		t.Fatalf("omitted must leave the group: status %d group %v", rec.Code, writer.group)
	}
	writer.group = nil
	for body, want := range map[string]string{
		`"attribute_group":"basic"`: "is on every product",
		`"attribute_group":"nope"`:  "does not exist",
	} {
		rec = post(`{"product_ids":["` + batchHTTPID1 + `"],` + body + `}`)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), want) || writer.group != nil {
			t.Fatalf("%s: status %d %s", body, rec.Code, rec.Body.String())
		}
	}
	get := httptest.NewRecorder()
	newBatchAttrRouter(h).ServeHTTP(get, httptest.NewRequest("GET", "/api/v1/admin/products/batch-attributes", nil))
	if !strings.Contains(get.Body.String(), `"attribute_groups":[{"code":"apparel","label":"Apparel"},{"code":"electronics","label":"Electronics"}]`) {
		t.Fatalf("GET body: %s", get.Body.String())
	}

	failing := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, writer).WithGroups(batchAttrGroups{err: fmt.Errorf("config down")}), categoryBus(), adminapp.NewAuditor(sink))
	get = httptest.NewRecorder()
	newBatchAttrRouter(failing).ServeHTTP(get, httptest.NewRequest("GET", "/api/v1/admin/products/batch-attributes", nil))
	if get.Code != http.StatusInternalServerError {
		t.Fatalf("GET with a group failure: %d", get.Code)
	}

	unwired := admin.NewProductBatchAttributesHandler(adminapp.NewProductAttributeBatch(batchAttrDefs{}, writer), categoryBus(), adminapp.NewAuditor(sink))
	get = httptest.NewRecorder()
	newBatchAttrRouter(unwired).ServeHTTP(get, httptest.NewRequest("GET", "/api/v1/admin/products/batch-attributes", nil))
	if !strings.Contains(get.Body.String(), `"attribute_groups":[]`) {
		t.Fatalf("unwired GET: %s", get.Body.String())
	}
	req := httptest.NewRequest("POST", "/api/v1/admin/products/batch-attributes", strings.NewReader(`{"product_ids":["`+batchHTTPID1+`"],"attribute_group":"apparel"}`))
	rec = httptest.NewRecorder()
	newBatchAttrRouter(unwired).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("unwired set: %d", rec.Code)
	}
}
