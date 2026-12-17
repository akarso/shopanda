package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/admin"
	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// Audit actions for product documents (PR-1962c2).
const (
	auditProductDocumentsRead    admin.AuditAction = "product.documents.read"
	auditProductDocumentsReplace admin.AuditAction = "product.documents.replace"
)

// ProductDocumentsAdminHandler reads and replaces the PDF documents a
// product page lists (PR-1962c2).
type ProductDocumentsAdminHandler struct {
	documents *catalogApp.ProductDocuments
	products  catalogApp.RelatedProductLister
	bus       *event.Bus
	auditor   *admin.Auditor
}

// NewProductDocumentsAdminHandler creates the handler. bus may be nil (no
// product.updated event, so cached product pages wait for their TTL).
func NewProductDocumentsAdminHandler(documents *catalogApp.ProductDocuments, products catalogApp.RelatedProductLister, bus *event.Bus, auditor *admin.Auditor) *ProductDocumentsAdminHandler {
	if documents == nil || products == nil || auditor == nil {
		panic("http: product documents handler: nil dependency")
	}
	return &ProductDocumentsAdminHandler{documents: documents, products: products, bus: bus, auditor: auditor}
}

type productDocumentDTO struct {
	AssetID  string            `json:"asset_id"`
	Title    string            `json:"title"`
	Titles   map[string]string `json:"titles"`
	Filename string            `json:"filename,omitempty"`
	URL      string            `json:"url,omitempty"`
	Size     int64             `json:"size,omitempty"`
}

type productDocumentsBody struct {
	Documents []productDocumentDTO `json:"documents"`
}

// Get handles GET /api/v1/admin/products/{id}/documents.
func (h *ProductDocumentsAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		productID := strings.TrimSpace(r.PathValue("id"))
		out, err := h.load(r.Context(), productID)
		h.audit(r, auditProductDocumentsRead, productID, nil, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, out)
	}
}

// Put handles PUT /api/v1/admin/products/{id}/documents: the whole ordered
// list; an empty list removes every document.
func (h *ProductDocumentsAdminHandler) Put() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		productID := strings.TrimSpace(r.PathValue("id"))
		var req productDocumentsBody
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil || req.Documents == nil {
			err = apperror.Validation("invalid request body: send documents as a list")
			h.audit(r, auditProductDocumentsReplace, productID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		docs := make([]catalog.ProductDocument, len(req.Documents))
		for i, d := range req.Documents {
			docs[i] = catalog.ProductDocument{AssetID: d.AssetID, Title: d.Title, Titles: d.Titles}
		}
		details := map[string]interface{}{"documents": len(docs)}
		if err := h.documents.Replace(r.Context(), productID, docs); err != nil {
			h.audit(r, auditProductDocumentsReplace, productID, details, err)
			httpshared.JSONError(w, err)
			return
		}
		// The cached product page refreshes; never fails the response.
		publishProductUpdatedByID(r.Context(), h.bus, h.products, "product.documents", productID)
		out, err := h.load(r.Context(), productID)
		h.audit(r, auditProductDocumentsReplace, productID, details, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, out)
	}
}

func (h *ProductDocumentsAdminHandler) load(ctx context.Context, productID string) (productDocumentsBody, error) {
	found, err := h.products.ListByIDs(catalog.WithOperatorProductReadScope(ctx), []string{productID})
	if err != nil {
		return productDocumentsBody{}, err
	}
	if found[productID] == nil {
		return productDocumentsBody{}, apperror.NotFound("product not found")
	}
	views, err := h.documents.List(ctx, productID)
	if err != nil {
		return productDocumentsBody{}, err
	}
	out := productDocumentsBody{Documents: make([]productDocumentDTO, len(views))}
	for i, v := range views {
		titles := v.Titles
		if titles == nil {
			titles = map[string]string{}
		}
		out.Documents[i] = productDocumentDTO{AssetID: v.AssetID, Title: v.Title, Titles: titles, Filename: v.Filename, URL: v.URL, Size: v.Size}
	}
	return out, nil
}

func (h *ProductDocumentsAdminHandler) audit(r *http.Request, action admin.AuditAction, productID string, details map[string]interface{}, err error) {
	result, errMsg := "success", ""
	if err != nil {
		result, errMsg = "error", err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "product",
		ResourceID:   productID,
		Details:      mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r)),
		Result:       result,
		Error:        errMsg,
	})
}
