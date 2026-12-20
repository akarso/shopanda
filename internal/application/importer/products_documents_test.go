package importer_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

const docBase = "https://cdn.example/media/uploads/"

func docURL(i int) string { return fmt.Sprintf("%sd%d/doc.pdf", docBase, i) }

type fakeDocumentResolver struct {
	ids   map[string]string
	calls int
}

func (f *fakeDocumentResolver) ResolveDocumentURL(_ context.Context, url string) (string, error) {
	f.calls++
	if id, ok := f.ids[url]; ok {
		return id, nil
	}
	return "", errors.New("document URL is not a public PDF in the media library")
}

func libraryDocuments(n int) *fakeDocumentResolver {
	f := &fakeDocumentResolver{ids: map[string]string{}}
	for i := 1; i <= n; i++ {
		f.ids[docURL(i)] = fmt.Sprintf("d%d", i)
	}
	return f
}

type memDocumentStore struct {
	stored   map[string][]catalog.ProductDocument
	replaced map[string][]catalog.ProductDocument
	listErr  error
	saveErr  error
}

func (m *memDocumentStore) ListDocuments(_ context.Context, productID string) ([]catalog.ProductDocument, error) {
	return m.stored[productID], m.listErr
}

func (m *memDocumentStore) ReplaceDocuments(_ context.Context, productID string, docs []catalog.ProductDocument) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	if m.replaced == nil {
		m.replaced = map[string][]catalog.ProductDocument{}
	}
	m.replaced[productID] = docs
	return nil
}

func importDocumentsCSV(t *testing.T, csv string, existing *catalog.Product, store importer.DocumentStore, resolver importer.DocumentResolver) (*importer.Result, *mockProductRepo) {
	t.Helper()
	prodRepo := &mockProductRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		if existing != nil && slug == existing.Slug {
			return existing, nil
		}
		return nil, nil
	}}
	imp := importer.NewProductImporter(prodRepo, &mockVariantRepo{}, nil)
	if store != nil {
		imp = imp.WithDocuments(store, resolver)
	}
	result, err := imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result, prodRepo
}

// PR-1962c3: documents sets the PDF documents of a new product, in order,
// with optional titles after "::"; every row of the product repeats it
// (spacing may differ).
func TestImport_DocumentsOnCreate(t *testing.T) {
	cell := docURL(2) + " :: Care sheet | " + docURL(1) + "|  |" + docURL(3) + "::Kit: parts :: list"
	csv := "name,slug,sku,documents\n" +
		"Boot,boot,BOOT-41,\"" + cell + "\"\n" +
		"Boot,boot,BOOT-42,\"" + docURL(2) + "::Care sheet|" + docURL(1) + "|" + docURL(3) + ":: Kit: parts :: list \"\n" +
		"Sock,sock,SOCK-1,\n"
	store := &memDocumentStore{}
	resolver := libraryDocuments(3)
	result, repo := importDocumentsCSV(t, csv, nil, store, resolver)
	if len(result.Errors) > 0 || result.Products != 2 || result.Variants != 3 {
		t.Fatalf("result = %+v", result)
	}
	ids := createdIDs(repo)
	got := store.replaced[ids["boot"]]
	want := []catalog.ProductDocument{
		{AssetID: "d2", Title: "Care sheet", Titles: map[string]string{}},
		{AssetID: "d1", Titles: map[string]string{}},
		{AssetID: "d3", Title: "Kit: parts :: list", Titles: map[string]string{}},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("documents = %+v, want %+v", got, want)
	}
	if _, ok := store.replaced[ids["sock"]]; ok || len(store.replaced) != 1 {
		t.Fatalf("replaced = %+v", store.replaced)
	}
	for _, p := range repo.products {
		if _, ok := p.Attributes["documents"]; ok {
			t.Fatal("documents must not be an attribute")
		}
	}
	if resolver.calls != 3 {
		t.Fatalf("resolver calls = %d, want one per URL", resolver.calls)
	}
}

// An IPv6 host keeps its "::"; the title starts after the host.
func TestImport_DocumentsIPv6URL(t *testing.T) {
	u := "http://[::1]/media/uploads/d1/doc.pdf"
	store := &memDocumentStore{}
	resolver := &fakeDocumentResolver{ids: map[string]string{u: "d1"}}
	result, repo := importDocumentsCSV(t, "name,slug,sku,documents\nBoot,boot,B1,\""+u+"::Manual\"\n", nil, store, resolver)
	if len(result.Errors) > 0 {
		t.Fatalf("errors = %v", result.Errors)
	}
	if got := store.replaced[createdIDs(repo)["boot"]]; len(got) != 1 || got[0].AssetID != "d1" || got[0].Title != "Manual" {
		t.Fatalf("documents = %+v", got)
	}
}

func TestImport_DocumentsRefused(t *testing.T) {
	long := strings.Repeat("x", catalog.MaxProductDocumentTitle+1)
	many := make([]string, catalog.MaxProductDocuments+1)
	for i := range many {
		many[i] = docURL(i + 1)
	}
	for _, c := range []struct {
		name, rows string
		want       string
	}{
		{"not a pdf", "Boot,boot,B1," + docURL(1) + "|" + imgBase + "a1/img.png\n", `documents "` + imgBase + `a1/img.png": document URL is not a public PDF`},
		{"repeat", "Boot,boot,B1,\"" + docURL(1) + "|" + docURL(1) + "::Again\"\n", "documents repeats " + docURL(1)},
		{"title without url", "Boot,boot,B1,\"::Manual\"\n", "documents has a title without a URL: Manual"},
		{"too many", "Boot,boot,B1,\"" + strings.Join(many, "|") + "\"\n", "documents has 21 files (at most 20)"},
		{"long title", "Boot,boot,B1,\"" + docURL(1) + "::" + long + "\"\n", "documents: a document title may be at most 200 characters"},
		{"conflict", "Boot,boot,B1," + docURL(1) + "\nBoot,boot,B2," + docURL(2) + "\n", `conflicting documents values for slug "boot"`},
		{"blank row", "Boot,boot,B1," + docURL(1) + "\nBoot,boot,B2,\n", `conflicting documents values for slug "boot"`},
	} {
		store := &memDocumentStore{}
		result, repo := importDocumentsCSV(t, "name,slug,sku,documents\n"+c.rows, nil, store, libraryDocuments(25))
		if len(repo.products) != 0 || len(store.replaced) != 0 || !strings.Contains(strings.Join(result.Errors, "\n"), c.want) {
			t.Errorf("%s: products %d, errors %v", c.name, len(repo.products), result.Errors)
		}
	}
}

func TestImport_DocumentsNeedStoreAndMedia(t *testing.T) {
	csv := "name,slug,sku,documents\nBoot,boot,B1," + docURL(1) + "\nSock,sock,S1,\n"
	for name, c := range map[string]struct {
		store    importer.DocumentStore
		resolver importer.DocumentResolver
		want     string
	}{
		"no store": {nil, nil, "documents need the product documents store"},
		"no media": {&memDocumentStore{}, nil, "documents need the media library (media storage is not available to this import)"},
	} {
		result, repo := importDocumentsCSV(t, csv, nil, c.store, c.resolver)
		ids := createdIDs(repo)
		if _, boot := ids["boot"]; boot || ids["sock"] == "" || !strings.Contains(strings.Join(result.Errors, "\n"), c.want) {
			t.Errorf("%s: created %v, errors %v", name, ids, result.Errors)
		}
	}
}

// An existing product keeps its documents: the same list (titles with "|"
// as export writes them) is fine, another one is an error.
func TestImport_DocumentsOnExistingProduct(t *testing.T) {
	existing := &catalog.Product{ID: "p-boot", Name: "Boot", Slug: "boot", Type: catalog.TypeSimple, Status: catalog.StatusDraft}
	store := &memDocumentStore{stored: map[string][]catalog.ProductDocument{"p-boot": {
		{AssetID: "d1", Title: "Manual | EN"}, {AssetID: "d2", Titles: map[string]string{"pl": "Karta"}},
	}}}
	same := "name,slug,sku,documents\nBoot,boot,B1,\"" + docURL(1) + "::Manual / EN|" + docURL(2) + "\"\n"
	result, _ := importDocumentsCSV(t, same, existing, store, libraryDocuments(3))
	for _, e := range result.Errors {
		if strings.Contains(e, "documents") {
			t.Fatalf("same list: %v", result.Errors)
		}
	}
	for name, cell := range map[string]string{
		"other title": docURL(1) + "::Manual|" + docURL(2),
		"other order": docURL(2) + "|" + docURL(1) + "::Manual / EN",
		"other file":  docURL(1) + "::Manual / EN|" + docURL(3),
		"shorter":     docURL(1) + "::Manual / EN",
		"longer":      docURL(1) + "::Manual / EN|" + docURL(2) + "|" + docURL(3),
	} {
		result, _ := importDocumentsCSV(t, "name,slug,sku,documents\nBoot,boot,B1,\""+cell+"\"\n", existing, store, libraryDocuments(3))
		if !strings.Contains(strings.Join(result.Errors, "\n"), `documents updates via CSV are not supported (product "boot" has a different documents list)`) {
			t.Errorf("%s: errors %v", name, result.Errors)
		}
	}
	if len(store.replaced) != 0 {
		t.Fatalf("existing product written: %+v", store.replaced)
	}
	store.listErr = errors.New("db down")
	result, _ = importDocumentsCSV(t, same, existing, store, libraryDocuments(3))
	if !strings.Contains(strings.Join(result.Errors, "\n"), "documents: load stored list: db down") {
		t.Fatalf("list error: %v", result.Errors)
	}
}

// A save failure after create is reported on the product's lines; the
// product stays.
func TestImport_DocumentsSaveFailure(t *testing.T) {
	store := &memDocumentStore{saveErr: errors.New("db down")}
	result, repo := importDocumentsCSV(t, "name,slug,sku,documents\nBoot,boot,B1,"+docURL(1)+"\nBoot,boot,B2,"+docURL(1)+"\n", nil, store, libraryDocuments(1))
	if createdIDs(repo)["boot"] == "" {
		t.Fatal("product must be created")
	}
	want := []string{"line 2: documents: save: db down", "line 3: documents: save: db down"}
	if strings.Join(result.Errors, "\n") != strings.Join(want, "\n") {
		t.Fatalf("errors = %v", result.Errors)
	}
}

// Edges: exactly 20 files import; a URL shared by two products is resolved
// once; a product whose create fails gets no documents saved.
func TestImport_DocumentsEdges(t *testing.T) {
	twenty := make([]string, catalog.MaxProductDocuments)
	for i := range twenty {
		twenty[i] = docURL(i + 1)
	}
	store := &memDocumentStore{}
	resolver := libraryDocuments(25)
	csv := "name,slug,sku,documents\n" +
		"Boot,boot,B1,\"" + strings.Join(twenty, "|") + "\"\n" +
		"Sock,sock,S1," + docURL(1) + "\n"
	result, repo := importDocumentsCSV(t, csv, nil, store, resolver)
	ids := createdIDs(repo)
	if len(result.Errors) > 0 || len(store.replaced[ids["boot"]]) != 20 || len(store.replaced[ids["sock"]]) != 1 {
		t.Fatalf("errors %v, replaced %+v", result.Errors, store.replaced)
	}
	if resolver.calls != 20 {
		t.Fatalf("resolver calls = %d, want 20 (d1 once)", resolver.calls)
	}

	failing := &mockProductRepo{
		findBySlugFn: func(context.Context, string) (*catalog.Product, error) { return nil, nil },
		createFn:     func(context.Context, *catalog.Product) error { return errors.New("insert failed") },
	}
	store = &memDocumentStore{}
	imp := importer.NewProductImporter(failing, &mockVariantRepo{}, nil).WithDocuments(store, libraryDocuments(1))
	if _, err := imp.Import(context.Background(), strings.NewReader("name,slug,sku,documents\nBoot,boot,B1,"+docURL(1)+"\n")); err != nil {
		t.Fatal(err)
	}
	if len(store.replaced) != 0 {
		t.Fatalf("documents saved for a product that was not created: %+v", store.replaced)
	}
}
