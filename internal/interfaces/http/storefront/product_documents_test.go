package storefront_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/domain/translation"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type documentStubRepo struct {
	rows map[string][]catalog.ProductDocument
	err  error
}

func (m documentStubRepo) ListDocuments(_ context.Context, id string) ([]catalog.ProductDocument, error) {
	return m.rows[id], m.err
}

func (documentStubRepo) ReplaceDocuments(context.Context, string, []catalog.ProductDocument) error {
	return nil
}

type documentStubFiles map[string]media.PublicDocument

func (m documentStubFiles) PublicDocuments(_ context.Context, ids []string) (map[string]media.PublicDocument, error) {
	out := map[string]media.PublicDocument{}
	for _, id := range ids {
		if f, ok := m[id]; ok {
			out[id] = f
		}
	}
	return out, nil
}

func documentsPDP(t *testing.T, repo documentStubRepo, lang string) string {
	t.Helper()
	main := &catalog.Product{ID: "boot", Name: "Hiking Boot", Slug: "hiking-boot", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	products := &mockStorefrontRepo{findBySlugFn: func(context.Context, string) (*catalog.Product, error) { return main, nil }}
	files := documentStubFiles{
		"d1": {ID: "d1", Filename: "boot-manual.pdf", URL: "/media/uploads/d1/boot-manual.pdf", Size: 1258291},
		"d2": {ID: "d2", Filename: "care<sheet>.pdf", URL: "/media/uploads/d2/care.pdf", Size: 2048},
	}
	docs := catalogapp.NewProductDocuments(repo, relationStubProducts{}, files)
	h := storefront.NewStorefrontHandler(loadDefaultTheme(t), products, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithProductDocuments(docs)
	req := httptest.NewRequest(http.MethodGet, "/products/hiking-boot", nil)
	if lang != "" {
		req = req.WithContext(translation.WithLanguage(req.Context(), lang))
	}
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestStorefrontProduct_DocumentsSection(t *testing.T) {
	repo := documentStubRepo{rows: map[string][]catalog.ProductDocument{"boot": {
		{AssetID: "d1", Title: "Manual", Titles: map[string]string{"pl": "Instrukcja"}},
		{AssetID: "gone", Title: "Old"},
		{AssetID: "d2"},
	}}}
	body := documentsPDP(t, repo, "")
	for _, want := range []string{
		`id="product-documents-label"`,
		`<a href="/media/uploads/d1/boot-manual.pdf" target="_blank" rel="noopener">Manual</a>`,
		"PDF, 1.2 MB",
		`>care&lt;sheet&gt;.pdf</a>`,
		"PDF, 2 KB",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, ">Old<") {
		t.Fatal("a file that is no longer a public PDF must not show")
	}
	if i, j := strings.Index(body, "product-specs-label"), strings.Index(body, "product-documents-label"); i >= 0 && i > j {
		t.Fatal("documents come after specifications")
	}
	if j, k := strings.Index(body, "product-documents-label"), strings.Index(body, "product-reviews-label"); j > k {
		t.Fatal("documents come before reviews")
	}
	if pl := documentsPDP(t, repo, "pl"); !strings.Contains(pl, ">Instrukcja</a>") {
		t.Fatal("pl title missing")
	}
}

func TestStorefrontProduct_DocumentsHidden(t *testing.T) {
	for name, repo := range map[string]documentStubRepo{
		"none":            {rows: map[string][]catalog.ProductDocument{}},
		"failure":         {err: errors.New("db down")},
		"only gone files": {rows: map[string][]catalog.ProductDocument{"boot": {{AssetID: "gone"}}}},
	} {
		if body := documentsPDP(t, repo, ""); strings.Contains(body, "product-documents-label") {
			t.Errorf("%s: section shown", name)
		}
	}
}
