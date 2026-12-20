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

// Audit actions for product relations (PR-1980).
const (
	auditProductRelationsRead    admin.AuditAction = "product.relations.read"
	auditProductRelationsReplace admin.AuditAction = "product.relations.replace"
)

// ProductRelationsAdminHandler reads and replaces a product's upsells and
// cross-sells (PR-1980).
type ProductRelationsAdminHandler struct {
	relations *catalogApp.ProductRelations
	products  catalogApp.RelatedProductLister
	bus       *event.Bus
	auditor   *admin.Auditor
}

// NewProductRelationsAdminHandler creates the handler. bus may be nil (no
// product.updated event, so cached product pages wait for their TTL).
func NewProductRelationsAdminHandler(relations *catalogApp.ProductRelations, products catalogApp.RelatedProductLister, bus *event.Bus, auditor *admin.Auditor) *ProductRelationsAdminHandler {
	if relations == nil || products == nil || auditor == nil {
		panic("http: product relations handler: nil dependency")
	}
	return &ProductRelationsAdminHandler{relations: relations, products: products, bus: bus, auditor: auditor}
}

type productRelationDTO struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

// replaceProductRelationsRequest: a missing key leaves that kind unchanged;
// an empty list clears it.
type replaceProductRelationsRequest struct {
	Upsell    *[]string `json:"upsell"`
	CrossSell *[]string `json:"cross_sell"`
}

// Get handles GET /api/v1/admin/products/{id}/relations.
func (h *ProductRelationsAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		productID := strings.TrimSpace(r.PathValue("id"))
		out, err := h.load(r.Context(), productID)
		h.audit(r, auditProductRelationsRead, productID, nil, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, out)
	}
}

// Put handles PUT /api/v1/admin/products/{id}/relations.
func (h *ProductRelationsAdminHandler) Put() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		productID := strings.TrimSpace(r.PathValue("id"))
		var req replaceProductRelationsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			err = apperror.Validation("invalid request body")
			h.audit(r, auditProductRelationsReplace, productID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		details := map[string]interface{}{}
		for _, item := range []struct {
			kind catalog.RelationKind
			ids  *[]string
		}{{catalog.RelationUpsell, req.Upsell}, {catalog.RelationCrossSell, req.CrossSell}} {
			if item.ids == nil {
				continue
			}
			if err := h.relations.Replace(r.Context(), productID, item.kind, *item.ids); err != nil {
				h.audit(r, auditProductRelationsReplace, productID, details, err)
				httpshared.JSONError(w, err)
				return
			}
			details[string(item.kind)] = len(*item.ids)
		}
		h.publishProductUpdated(r.Context(), productID)
		out, err := h.load(r.Context(), productID)
		h.audit(r, auditProductRelationsReplace, productID, details, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, out)
	}
}

func (h *ProductRelationsAdminHandler) load(ctx context.Context, productID string) (map[string][]productRelationDTO, error) {
	out := make(map[string][]productRelationDTO, 2)
	for _, kind := range catalog.RelationKinds() {
		products, err := h.relations.List(ctx, productID, kind)
		if err != nil {
			return nil, err
		}
		rows := make([]productRelationDTO, 0, len(products))
		for _, p := range products {
			rows = append(rows, productRelationDTO{ID: p.ID, Name: p.Name, Slug: p.Slug, Type: string(p.Type), Status: string(p.Status)})
		}
		out[string(kind)] = rows
	}
	return out, nil
}

// publishProductUpdated lets the product's cached page and search entry
// refresh. Like other admin side effects it never fails the response.
func (h *ProductRelationsAdminHandler) publishProductUpdated(ctx context.Context, productID string) {
	publishProductUpdatedByID(ctx, h.bus, h.products, "product.relations", productID)
}

// publishProductUpdatedByID publishes product.updated for productID from
// source (relations, documents). Nothing when bus is nil or the product
// cannot be read.
func publishProductUpdatedByID(ctx context.Context, bus *event.Bus, products catalogApp.RelatedProductLister, source, productID string) {
	if bus == nil {
		return
	}
	found, err := products.ListByIDs(catalog.WithOperatorProductReadScope(ctx), []string{productID})
	if err != nil || found[productID] == nil {
		return
	}
	p := found[productID]
	evt := event.New(catalog.EventProductUpdated, source, catalog.ProductUpdatedData{
		ProductID: p.ID, Name: p.Name, Slug: p.Slug, Status: p.Status,
	})
	if err := bus.Publish(ctx, evt); err != nil {
		bus.PublishAsync(ctx, evt)
	}
}

func (h *ProductRelationsAdminHandler) audit(r *http.Request, action admin.AuditAction, productID string, details map[string]interface{}, err error) {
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
