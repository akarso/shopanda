package catalog

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// DocumentFiles finds public PDFs of the media library by id; others are
// left out. The media service implements it.
type DocumentFiles interface {
	PublicDocuments(ctx context.Context, assetIDs []string) (map[string]media.PublicDocument, error)
}

// ProductDocuments manages the PDF documents a product page lists
// (PR-1962c2).
type ProductDocuments struct {
	repo     catalog.ProductDocumentRepository
	products RelatedProductLister
	files    DocumentFiles
}

// NewProductDocuments creates the service.
func NewProductDocuments(repo catalog.ProductDocumentRepository, products RelatedProductLister, files DocumentFiles) *ProductDocuments {
	if repo == nil || products == nil || files == nil {
		panic("catalog.NewProductDocuments: nil dependency")
	}
	return &ProductDocuments{repo: repo, products: products, files: files}
}

// ProductDocumentView is a listed document with its file, for the admin.
// A file that is no longer a public PDF has an empty URL.
type ProductDocumentView struct {
	catalog.ProductDocument
	Filename string
	URL      string
	Size     int64
}

// ShownDocument is a document as the product page links it.
type ShownDocument struct {
	Title string
	URL   string
	Size  int64
}

// Replace sets the ordered list of productID. The product must exist (any
// status) and every file must be a public PDF of the media library.
func (s *ProductDocuments) Replace(ctx context.Context, productID string, docs []catalog.ProductDocument) error {
	docs, err := catalog.NormalizeProductDocuments(docs)
	if err != nil {
		return err
	}
	found, err := s.products.ListByIDs(catalog.WithOperatorProductReadScope(ctx), []string{productID})
	if err != nil {
		return fmt.Errorf("product documents: load product: %w", err)
	}
	if found[productID] == nil {
		return apperror.NotFound("product not found")
	}
	files, err := s.files.PublicDocuments(ctx, assetIDs(docs))
	if err != nil {
		return fmt.Errorf("product documents: load files: %w", err)
	}
	for _, d := range docs {
		if _, ok := files[d.AssetID]; !ok {
			return apperror.Validation("not a public PDF in the media library: " + d.AssetID)
		}
	}
	return s.repo.ReplaceDocuments(ctx, productID, docs)
}

// List returns the documents of productID with their files, in order.
func (s *ProductDocuments) List(ctx context.Context, productID string) ([]ProductDocumentView, error) {
	docs, files, err := s.load(ctx, productID)
	if err != nil {
		return nil, err
	}
	out := make([]ProductDocumentView, len(docs))
	for i, d := range docs {
		f := files[d.AssetID]
		out[i] = ProductDocumentView{ProductDocument: d, Filename: f.Filename, URL: f.URL, Size: f.Size}
	}
	return out, nil
}

// Shown returns the documents the product page links, in order, titled
// for lang (then the default title, then the file name). A file that is no
// longer a public PDF is left out.
func (s *ProductDocuments) Shown(ctx context.Context, productID, lang string) ([]ShownDocument, error) {
	docs, files, err := s.load(ctx, productID)
	if err != nil {
		return nil, err
	}
	var out []ShownDocument
	for _, d := range docs {
		f, ok := files[d.AssetID]
		if !ok {
			continue
		}
		title := d.TitleFor(lang)
		if title == "" {
			title = f.Filename
		}
		out = append(out, ShownDocument{Title: title, URL: f.URL, Size: f.Size})
	}
	return out, nil
}

func (s *ProductDocuments) load(ctx context.Context, productID string) ([]catalog.ProductDocument, map[string]media.PublicDocument, error) {
	docs, err := s.repo.ListDocuments(ctx, productID)
	if err != nil || len(docs) == 0 {
		return docs, nil, err
	}
	files, err := s.files.PublicDocuments(ctx, assetIDs(docs))
	if err != nil {
		return nil, nil, fmt.Errorf("product documents: load files: %w", err)
	}
	return docs, files, nil
}

func assetIDs(docs []catalog.ProductDocument) []string {
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.AssetID
	}
	return ids
}
