package storefront

import (
	"net/http"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/translation"
)

// StorefrontProductDocument is one link of the product page Documents
// section (PR-1962c2).
type StorefrontProductDocument struct {
	Title string
	URL   string
	Size  string // "1.2 MB" in the store's number format
}

// WithProductDocuments shows the documents a product lists on its page
// (PR-1962c2).
func (h *StorefrontHandler) WithProductDocuments(documents *catalogapp.ProductDocuments) *StorefrontHandler {
	h.documents = documents
	return h
}

// productDocuments returns the Documents links of product in the request
// language, or nil. A failure is logged and hides the section. A documents
// save publishes product.updated, which purges the cached page.
func (h *StorefrontHandler) productDocuments(r *http.Request, product *catalog.Product) []StorefrontProductDocument {
	if h.documents == nil || product == nil {
		return nil
	}
	ctx := r.Context()
	shown, err := h.documents.Shown(ctx, product.ID, translation.LanguageFromContext(ctx))
	if err != nil {
		if h.log != nil {
			h.log.Warn("storefront.product_documents.failed", map[string]interface{}{"product_id": product.ID, "error": err.Error()})
		}
		return nil
	}
	format := storefrontLocale(ctx)
	out := make([]StorefrontProductDocument, len(shown))
	for i, d := range shown {
		out[i] = StorefrontProductDocument{Title: d.Title, URL: d.URL, Size: format.FileSize(d.Size)}
	}
	return out
}
