package catalog_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type memDocuments struct {
	rows     map[string][]catalog.ProductDocument
	listErr  error
	replaced int
}

func (m *memDocuments) ListDocuments(_ context.Context, productID string) ([]catalog.ProductDocument, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return append([]catalog.ProductDocument{}, m.rows[productID]...), nil
}

func (m *memDocuments) ReplaceDocuments(_ context.Context, productID string, docs []catalog.ProductDocument) error {
	m.replaced++
	m.rows[productID] = append([]catalog.ProductDocument{}, docs...)
	return nil
}

type memFiles struct {
	files map[string]media.PublicDocument
	err   error
	asked [][]string
}

func (m *memFiles) PublicDocuments(_ context.Context, ids []string) (map[string]media.PublicDocument, error) {
	m.asked = append(m.asked, ids)
	if m.err != nil {
		return nil, m.err
	}
	out := map[string]media.PublicDocument{}
	for _, id := range ids {
		if f, ok := m.files[id]; ok {
			out[id] = f
		}
	}
	return out, nil
}

func documentsFixture() (*catalogapp.ProductDocuments, *memDocuments, *memFiles) {
	repo := &memDocuments{rows: map[string][]catalog.ProductDocument{}}
	files := &memFiles{files: map[string]media.PublicDocument{
		"d1": {ID: "d1", Filename: "manual.pdf", URL: "/media/uploads/d1/manual.pdf", Size: 2048},
		"d2": {ID: "d2", Filename: "sheet.pdf", URL: "/media/uploads/d2/sheet.pdf", Size: 10},
	}}
	products := memProducts{"p1": {ID: "p1", Status: catalog.StatusDraft}}
	return catalogapp.NewProductDocuments(repo, products, files), repo, files
}

func TestProductDocuments_Replace(t *testing.T) {
	svc, repo, files := documentsFixture()
	ctx := context.Background()
	err := svc.Replace(ctx, "p1", []catalog.ProductDocument{{AssetID: " d2 ", Title: " Sheet "}, {AssetID: ""}, {AssetID: "d1", Titles: map[string]string{"pl": "Instrukcja"}}})
	if err != nil {
		t.Fatal(err)
	}
	got := repo.rows["p1"]
	if len(got) != 2 || got[0].AssetID != "d2" || got[0].Title != "Sheet" || got[1].AssetID != "d1" || got[1].Titles["pl"] != "Instrukcja" {
		t.Fatalf("stored %+v", got)
	}
	if strings.Join(files.asked[0], ",") != "d2,d1" {
		t.Fatalf("asked %v", files.asked)
	}
	if err := svc.Replace(ctx, "p1", nil); err != nil || len(repo.rows["p1"]) != 0 {
		t.Fatalf("clear: %v, %+v", err, repo.rows["p1"])
	}
}

func TestProductDocuments_ReplaceRefused(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name    string
		product string
		docs    []catalog.ProductDocument
		files   error
		code    apperror.Code
		want    string
	}{
		{"unknown product", "nope", nil, nil, apperror.CodeNotFound, "product not found"},
		{"not a public pdf", "p1", []catalog.ProductDocument{{AssetID: "d1"}, {AssetID: "img"}}, nil, apperror.CodeValidation, "not a public PDF in the media library: img"},
		{"invalid list", "p1", []catalog.ProductDocument{{AssetID: "d1"}, {AssetID: "d1"}}, nil, apperror.CodeValidation, "listed twice"},
	} {
		svc, repo, _ := documentsFixture()
		err := svc.Replace(ctx, c.product, c.docs)
		if !apperror.Is(err, c.code) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if repo.replaced != 0 {
			t.Errorf("%s: replaced", c.name)
		}
	}
	svc, repo, files := documentsFixture()
	files.err = errors.New("db down")
	if err := svc.Replace(ctx, "p1", []catalog.ProductDocument{{AssetID: "d1"}}); !errors.Is(err, files.err) || repo.replaced != 0 {
		t.Fatalf("files error: %v", err)
	}
}

func TestProductDocuments_ListAndShown(t *testing.T) {
	svc, repo, files := documentsFixture()
	ctx := context.Background()
	repo.rows["p1"] = []catalog.ProductDocument{
		{AssetID: "d2"},
		{AssetID: "gone", Title: "Old"},
		{AssetID: "d1", Title: "Manual", Titles: map[string]string{"pl": "Instrukcja"}},
	}
	list, err := svc.List(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Filename != "sheet.pdf" || list[0].Size != 10 || list[1].URL != "" || list[1].Title != "Old" || list[2].URL != "/media/uploads/d1/manual.pdf" {
		t.Fatalf("list %+v", list)
	}
	shown, err := svc.Shown(ctx, "p1", "pl")
	if err != nil {
		t.Fatal(err)
	}
	want := []catalogapp.ShownDocument{
		{Title: "sheet.pdf", URL: "/media/uploads/d2/sheet.pdf", Size: 10},
		{Title: "Instrukcja", URL: "/media/uploads/d1/manual.pdf", Size: 2048},
	}
	if len(shown) != 2 || shown[0] != want[0] || shown[1] != want[1] {
		t.Fatalf("shown %+v", shown)
	}
	if shown, _ := svc.Shown(ctx, "p1", "en"); shown[1].Title != "Manual" {
		t.Fatalf("en title %q", shown[1].Title)
	}
	none, err := svc.Shown(ctx, "other", "pl")
	if err != nil || none != nil {
		t.Fatalf("none = %+v, %v", none, err)
	}
	if empty, err := svc.List(ctx, "other"); err != nil || len(empty) != 0 {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
	n := len(files.asked)
	_, _ = svc.Shown(ctx, "other", "pl")
	if len(files.asked) != n {
		t.Fatal("no documents: no file lookup")
	}
	files.err = errors.New("db down")
	if _, err := svc.Shown(ctx, "p1", "pl"); !errors.Is(err, files.err) {
		t.Fatalf("files error: %v", err)
	}
	repo.listErr = errors.New("list down")
	if _, err := svc.List(ctx, "p1"); !errors.Is(err, repo.listErr) {
		t.Fatalf("list error: %v", err)
	}
}

func TestNewProductDocuments_NilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("want panic")
		}
	}()
	catalogapp.NewProductDocuments(nil, memProducts{}, &memFiles{})
}
