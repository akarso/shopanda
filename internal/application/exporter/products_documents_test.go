package exporter_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type documentViews struct {
	byProduct map[string][]catalogapp.ProductDocumentView
	calls     []string
	err       error
}

func (d *documentViews) List(_ context.Context, productID string) ([]catalogapp.ProductDocumentView, error) {
	d.calls = append(d.calls, productID)
	return d.byProduct[productID], d.err
}

type urlDocuments map[string]string // URL → asset id

func (u urlDocuments) ResolveDocumentURL(_ context.Context, url string) (string, error) {
	if id, ok := u[url]; ok {
		return id, nil
	}
	return "", errors.New("not a public PDF")
}

type docStore map[string][]catalog.ProductDocument

func (s docStore) ListDocuments(_ context.Context, id string) ([]catalog.ProductDocument, error) {
	return s[id], nil
}

func (s docStore) ReplaceDocuments(_ context.Context, id string, docs []catalog.ProductDocument) error {
	s[id] = docs
	return nil
}

func view(id, url, title string) catalogapp.ProductDocumentView {
	return catalogapp.ProductDocumentView{ProductDocument: catalog.ProductDocument{AssetID: id, Title: title}, URL: url}
}

// PR-1962c3: export writes documents as "URL::Title|URL" ("|" in a title
// becomes "/"; a file without a public URL is left out), on every row of
// the product, and import into an empty shop gives the same list back.
func TestProductCSV_DocumentsRoundTrip(t *testing.T) {
	const u1, u2, u3 = "https://cdn.example/media/uploads/d1/m.pdf", "https://cdn.example/media/uploads/d2/s.pdf", "https://cdn.example/media/uploads/d3/c.pdf"
	product := func(id string) catalog.Product {
		return catalog.Product{ID: id, Name: id, Slug: id + "-slug", Type: catalog.TypeSimple, Status: catalog.StatusDraft, VisibilityModes: catalog.DefaultVisibilityAxes()}
	}
	src := &mockProductRepo{products: []catalog.Product{product("boot"), product("sock")}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"boot": {{ID: "v1", ProductID: "boot", SKU: "B-41"}, {ID: "v2", ProductID: "boot", SKU: "B-42"}},
		"sock": {{ID: "v3", ProductID: "sock", SKU: "S-1"}},
	}}
	docs := &documentViews{byProduct: map[string][]catalogapp.ProductDocumentView{
		"boot": {view("d2", u2, "Care | wash"), view("gone", "", "Old"), view("d1", u1, ""), view("d3", u3, "Kit :: parts")},
	}}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).WithDocuments(docs).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if fmt.Sprint(docs.calls) != "[boot sock]" {
		t.Fatalf("listed %v, want each product once", docs.calls)
	}
	records := parseCSV(t, bytes.NewBuffer(buf.Bytes()))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	cell := u2 + "::Care / wash|" + u1 + "|" + u3 + "::Kit :: parts"
	want := map[string]string{"B-41": cell, "B-42": cell, "S-1": ""}
	for _, r := range records[1:] {
		if got := r[col["documents"]]; got != want[r[col["sku"]]] {
			t.Fatalf("%s documents = %q, want %q", r[col["sku"]], got, want[r[col["sku"]]])
		}
	}

	dst := &roundTripProductRepo{}
	store := docStore{}
	res, err := importer.NewProductImporter(dst, &recordingVariantRepo{}, nil).
		WithDocuments(store, urlDocuments{u1: "d1", u2: "d2", u3: "d3"}).
		Import(context.Background(), bytes.NewReader(buf.Bytes()))
	if err != nil || len(res.Errors) != 0 || res.Products != 2 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	var bootID string
	for _, p := range dst.products {
		if p.Slug == "boot-slug" {
			bootID = p.ID
		}
	}
	got := store[bootID]
	if len(got) != 3 || got[0].AssetID != "d2" || got[0].Title != "Care / wash" || got[1].AssetID != "d1" || got[1].Title != "" || got[2].Title != "Kit :: parts" || len(store) != 1 {
		t.Fatalf("imported = %+v", store)
	}
}

func TestProductExport_DocumentsErrorAndNone(t *testing.T) {
	src := &mockProductRepo{products: []catalog.Product{{ID: "boot", Name: "Boot", Slug: "boot", Type: catalog.TypeSimple, VisibilityModes: catalog.DefaultVisibilityAxes()}}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{"boot": {{ID: "v1", ProductID: "boot", SKU: "B-41"}}}}
	_, err := exporter.NewProductExporter(src, vars).WithDocuments(&documentViews{err: errors.New("db down")}).Export(context.Background(), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "export: list documents of boot: db down") {
		t.Fatalf("err = %v", err)
	}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	records := parseCSV(t, &buf)
	for i, h := range records[0] {
		if h == "documents" && records[1][i] != "" {
			t.Fatalf("documents without a lister = %q", records[1][i])
		}
	}
}
