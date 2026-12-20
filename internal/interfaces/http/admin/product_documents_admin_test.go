package admin_test

import (
	"bytes"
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
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type documentsMemRepo struct {
	rows map[string][]catalog.ProductDocument
}

func (m *documentsMemRepo) ListDocuments(_ context.Context, id string) ([]catalog.ProductDocument, error) {
	return append([]catalog.ProductDocument{}, m.rows[id]...), nil
}

func (m *documentsMemRepo) ReplaceDocuments(_ context.Context, id string, docs []catalog.ProductDocument) error {
	m.rows[id] = append([]catalog.ProductDocument{}, docs...)
	return nil
}

type documentsFiles map[string]media.PublicDocument

func (m documentsFiles) PublicDocuments(_ context.Context, ids []string) (map[string]media.PublicDocument, error) {
	out := map[string]media.PublicDocument{}
	for _, id := range ids {
		if f, ok := m[id]; ok {
			out[id] = f
		}
	}
	return out, nil
}

func newDocumentsHandler(t *testing.T, withBus bool) (*admin.ProductDocumentsAdminHandler, *documentsMemRepo, *[]string, *bytes.Buffer) {
	t.Helper()
	repo := &documentsMemRepo{rows: map[string][]catalog.ProductDocument{}}
	products := relationsProducts{"main": {ID: "main", Name: "Main", Slug: "main", Type: catalog.TypeSimple, Status: catalog.StatusDraft}}
	files := documentsFiles{"d1": {ID: "d1", Filename: "manual.pdf", URL: "/media/uploads/d1/manual.pdf", Size: 2048}}
	var published []string
	var bus *event.Bus
	if withBus {
		bus = event.NewBus(logger.NewWithWriter(io.Discard, "error"))
		bus.On(catalog.EventProductUpdated, func(_ context.Context, evt event.Event) error {
			published = append(published, evt.Source+":"+evt.Data.(catalog.ProductUpdatedData).ProductID)
			return nil
		})
	}
	audit := &bytes.Buffer{}
	svc := catalogapp.NewProductDocuments(repo, products, files)
	h := admin.NewProductDocumentsAdminHandler(svc, products, bus, adminapp.NewAuditor(logger.NewWithWriter(audit, "info")))
	return h, repo, &published, audit
}

func serveDocuments(h http.HandlerFunc, method, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/admin/products/"+id+"/documents", strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestProductDocumentsAdmin_PutThenGet(t *testing.T) {
	h, repo, published, audit := newDocumentsHandler(t, true)
	rec := serveDocuments(h.Put(), http.MethodPut, "main", `{"documents":[{"asset_id":"d1","title":" Manual ","titles":{"pl":"Instrukcja"}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT %d: %s", rec.Code, rec.Body.String())
	}
	if got := repo.rows["main"]; len(got) != 1 || got[0].Title != "Manual" || got[0].Titles["pl"] != "Instrukcja" {
		t.Fatalf("stored %+v", got)
	}
	if len(*published) != 1 || (*published)[0] != "product.documents:main" {
		t.Fatalf("published %v", *published)
	}
	want := `{"data":{"documents":[{"asset_id":"d1","title":"Manual","titles":{"pl":"Instrukcja"},"filename":"manual.pdf","url":"/media/uploads/d1/manual.pdf","size":2048}]},"error":null}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("PUT body\n got %s\nwant %s", got, want)
	}
	if !strings.Contains(audit.String(), `"product.documents.replace"`) || !strings.Contains(audit.String(), `"detail_documents":1`) {
		t.Fatalf("audit %s", audit.String())
	}

	repo.rows["main"] = append(repo.rows["main"], catalog.ProductDocument{AssetID: "gone"})
	rec = serveDocuments(h.Get(), http.MethodGet, "main", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			Documents []map[string]interface{} `json:"documents"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	gone := body.Data.Documents[1]
	if len(body.Data.Documents) != 2 || gone["asset_id"] != "gone" || gone["url"] != nil || gone["titles"] == nil {
		t.Fatalf("GET %s", rec.Body.String())
	}
	if !strings.Contains(audit.String(), `"product.documents.read"`) {
		t.Fatal("read not audited")
	}

	rec = serveDocuments(h.Put(), http.MethodPut, "main", `{"documents":[]}`)
	if rec.Code != http.StatusOK || len(repo.rows["main"]) != 0 || !strings.Contains(rec.Body.String(), `"documents":[]`) {
		t.Fatalf("clear %d: %s", rec.Code, rec.Body.String())
	}
}

func TestProductDocumentsAdmin_Refused(t *testing.T) {
	h, repo, published, audit := newDocumentsHandler(t, true)
	for _, c := range []struct {
		name, id, body string
		code           int
		want           string
	}{
		{"no list", "main", `{}`, http.StatusUnprocessableEntity, "send documents as a list"},
		{"null list", "main", `{"documents":null}`, http.StatusUnprocessableEntity, "send documents as a list"},
		{"unknown field", "main", `{"documents":[],"extra":1}`, http.StatusUnprocessableEntity, "send documents as a list"},
		{"broken json", "main", `{`, http.StatusUnprocessableEntity, "send documents as a list"},
		{"not a pdf", "main", `{"documents":[{"asset_id":"img"}]}`, http.StatusUnprocessableEntity, "not a public PDF"},
		{"unknown product", "nope", `{"documents":[]}`, http.StatusNotFound, "product not found"},
	} {
		rec := serveDocuments(h.Put(), http.MethodPut, c.id, c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if len(repo.rows) != 0 || len(*published) != 0 {
		t.Fatalf("changed: %v %v", repo.rows, *published)
	}
	if n := strings.Count(audit.String(), `"result":"error"`); n != 6 {
		t.Fatalf("audited errors = %d: %s", n, audit.String())
	}
	if rec := serveDocuments(h.Get(), http.MethodGet, "nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET unknown %d", rec.Code)
	}
}

func TestProductDocumentsAdmin_NoBus(t *testing.T) {
	h, repo, _, _ := newDocumentsHandler(t, false)
	if rec := serveDocuments(h.Put(), http.MethodPut, "main", `{"documents":[{"asset_id":"d1"}]}`); rec.Code != http.StatusOK || len(repo.rows["main"]) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestNewProductDocumentsAdminHandler_NilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("want panic")
		}
	}()
	admin.NewProductDocumentsAdminHandler(nil, relationsProducts{}, nil, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))
}
