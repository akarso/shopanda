package admin

import (
	"encoding/json"
	"net/http"
	"sort"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// maxBatchAttributesBodyBytes fits 500 ids plus attribute values with room.
const maxBatchAttributesBodyBytes = 256 << 10

// ProductBatchAttributesHandler serves the product list's "Update attributes"
// action (PR-1985): GET lists the attributes the form offers, POST writes the
// chosen values onto the selected products.
type ProductBatchAttributesHandler struct {
	batch   *admin.ProductAttributeBatch
	bus     *event.Bus
	auditor *admin.Auditor
}

// NewProductBatchAttributesHandler creates the handler. bus may be nil (no
// product.updated events, so search and cache refresh later).
func NewProductBatchAttributesHandler(batch *admin.ProductAttributeBatch, bus *event.Bus, auditor *admin.Auditor) *ProductBatchAttributesHandler {
	if batch == nil {
		panic("ProductBatchAttributesHandler: batch service must not be nil")
	}
	if auditor == nil {
		panic("ProductBatchAttributesHandler: auditor must not be nil")
	}
	return &ProductBatchAttributesHandler{batch: batch, bus: bus, auditor: auditor}
}

type batchAttributeDTO struct {
	Code     string                    `json:"code"`
	Label    string                    `json:"label"`
	Type     string                    `json:"type"`
	Required bool                      `json:"required"`
	Options  []catalog.AttributeOption `json:"options,omitempty"`
}

type batchAttributesRequest struct {
	ProductIDs []string               `json:"product_ids"`
	Attributes map[string]interface{} `json:"attributes"`
	// TaxClass: omitted or null leaves each product's class; "" sets the
	// shop default (PR-1913j).
	TaxClass *string `json:"tax_class"`
	// AttributeGroup: omitted or null leaves each product's group; ""
	// clears it (PR-2157b).
	AttributeGroup *string `json:"attribute_group"`
}

type batchAttributeGroupDTO struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// Attributes handles GET /api/v1/admin/products/batch-attributes.
func (h *ProductBatchAttributesHandler) Attributes() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defs, err := h.batch.Attributes(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		out := make([]batchAttributeDTO, 0, len(defs))
		for _, d := range defs {
			out = append(out, batchAttributeDTO{
				Code:     d.Code,
				Label:    d.Label,
				Type:     string(d.Type),
				Required: d.Required,
				Options:  d.Options,
			})
		}
		groups, err := h.batch.ChoosableGroups(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		groupsOut := make([]batchAttributeGroupDTO, 0, len(groups))
		for _, g := range groups {
			groupsOut = append(groupsOut, batchAttributeGroupDTO{Code: g.Code, Label: g.Label})
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"attributes":       out,
			"tax_classes":      catalog.ProductTaxClasses,
			"attribute_groups": groupsOut,
			"max_products":     admin.MaxBatchAttributeProducts,
		})
	}
}

// Apply handles POST /api/v1/admin/products/batch-attributes. Body:
// {"product_ids": [...], "attributes": {code: value}, "tax_class": "reduced"}.
// Only the attributes in the body are written; tax_class is optional. One audit entry per request; one product.updated
// event per product after the write.
func (h *ProductBatchAttributesHandler) Apply() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req batchAttributesRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBatchAttributesBodyBytes))
		if err := dec.Decode(&req); err != nil {
			err = apperror.Validation("invalid request body")
			h.audit(r, 0, nil, req, err)
			httpshared.JSONError(w, err)
			return
		}
		ids, err := h.batch.Apply(r.Context(), req.ProductIDs, req.Attributes, req.TaxClass, req.AttributeGroup)
		if err != nil {
			// Rejected ids are not logged one by one: the list may be
			// over the cap or malformed.
			h.audit(r, len(req.ProductIDs), nil, req, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, len(ids), ids, req, nil)
		h.publishUpdated(r, ids)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"updated":     len(ids),
			"product_ids": ids,
		})
	}
}

// publishUpdated sends product.updated per product so search and caches
// refresh. Attributes do not change the slug, so async-only (no rewrite).
func (h *ProductBatchAttributesHandler) publishUpdated(r *http.Request, ids []string) {
	if h.bus == nil {
		return
	}
	for _, id := range ids {
		h.bus.PublishAsync(r.Context(), event.New(catalog.EventProductUpdated, "product.admin.batch_attributes",
			catalog.ProductUpdatedData{ProductID: id}))
	}
}

func (h *ProductBatchAttributesHandler) audit(r *http.Request, count int, ids []string, req batchAttributesRequest, err error) {
	codes := make([]string, 0, len(req.Attributes))
	for code := range req.Attributes {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	details := mergeAuditDetails(map[string]interface{}{
		"product_count":   count,
		"attribute_codes": codes,
	}, fullAdminScopeDetailsFromRequest(r))
	if ids != nil {
		details["product_ids"] = ids
	}
	if req.TaxClass != nil {
		details["tax_class"] = *req.TaxClass
	}
	if req.AttributeGroup != nil {
		details["attribute_group"] = *req.AttributeGroup
	}
	entry := admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       admin.AuditProductBatchAttributes,
		ResourceType: "product",
		Result:       "success",
		Details:      details,
	}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}
