package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/pricing"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// maxPriceBatchBodyBytes fits pricing.MaxPriceBatchRows rows with room.
const maxPriceBatchBodyBytes = 64 << 10

// maxPriceGridFilterRunes caps the sku and product filters.
const maxPriceGridFilterRunes = 100

// PriceGridAdminHandler serves the Bulk Prices grid (PR-1972b): one list
// read per page with each row's price, and one batch save. The store and
// currency come from the admin scope, like the single price endpoints.
type PriceGridAdminHandler struct {
	grid    pricing.PriceGridReader
	batch   *admin.PriceBatch
	auditor *admin.Auditor
	bus     *event.Bus
}

// NewPriceGridAdminHandler creates the handler. bus may be nil (no
// price.upserted events, so search and cache refresh later).
func NewPriceGridAdminHandler(grid pricing.PriceGridReader, batch *admin.PriceBatch, auditor *admin.Auditor, bus *event.Bus) *PriceGridAdminHandler {
	if grid == nil {
		panic("PriceGridAdminHandler: grid reader must not be nil")
	}
	if batch == nil {
		panic("PriceGridAdminHandler: batch service must not be nil")
	}
	if auditor == nil {
		panic("PriceGridAdminHandler: auditor must not be nil")
	}
	return &PriceGridAdminHandler{grid: grid, batch: batch, auditor: auditor, bus: bus}
}

type priceGridRowDTO struct {
	VariantID      string                 `json:"variant_id"`
	ProductID      string                 `json:"product_id"`
	SKU            string                 `json:"sku"`
	ProductName    string                 `json:"product_name"`
	VariantName    string                 `json:"variant_name"`
	Price          map[string]interface{} `json:"price"`
	GlobalFallback map[string]interface{} `json:"global_fallback"`
	PriceScope     string                 `json:"price_scope"`
}

func amountPayload(amount *int64) map[string]interface{} {
	if amount == nil {
		return nil
	}
	return map[string]interface{}{"amount": *amount}
}

// List handles GET /api/v1/admin/prices: offset, limit (1..100), sku,
// product. Each row carries the scope's price, its scope (global, store or
// unset) and, for a store without its own row, the global fallback.
func (h *PriceGridAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		currency := ResolveCurrencyScopeID(r)
		storeID := ResolveStoreScopeID(r)
		if currency == "" {
			h.audit(r, admin.AuditPriceRead, nil, apperror.Validation("currency context is required"))
			httpshared.JSONError(w, apperror.Validation("currency context is required"))
			return
		}
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			h.audit(r, admin.AuditPriceRead, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		filter := pricing.PriceGridFilter{Currency: currency, StoreID: storeID, Offset: offset, Limit: limit}
		for _, f := range []struct {
			key  string
			dest *string
		}{{"sku", &filter.SKU}, {"product", &filter.Product}} {
			v := strings.TrimSpace(r.URL.Query().Get(f.key))
			if utf8.RuneCountInString(v) > maxPriceGridFilterRunes {
				verr := apperror.Validation(f.key + " must be at most 100 characters")
				h.audit(r, admin.AuditPriceRead, nil, verr)
				httpshared.JSONError(w, verr)
				return
			}
			*f.dest = v
		}
		rows, err := h.grid.ListPriceGrid(r.Context(), filter)
		if err != nil {
			h.audit(r, admin.AuditPriceRead, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		total, err := h.grid.CountPriceGrid(r.Context(), filter)
		if err != nil {
			h.audit(r, admin.AuditPriceRead, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		out := make([]priceGridRowDTO, 0, len(rows))
		for _, row := range rows {
			scope := "unset"
			if row.Amount != nil {
				scope = priceScopeForStore(storeID)
			}
			out = append(out, priceGridRowDTO{
				VariantID:      row.VariantID,
				ProductID:      row.ProductID,
				SKU:            row.SKU,
				ProductName:    row.ProductName,
				VariantName:    row.VariantName,
				Price:          amountPayload(row.Amount),
				GlobalFallback: amountPayload(row.GlobalFallback),
				PriceScope:     scope,
			})
		}
		details := map[string]interface{}{"offset": offset, "limit": limit, "count": len(out)}
		if filter.SKU != "" {
			details["sku"] = filter.SKU
		}
		if filter.Product != "" {
			details["product"] = filter.Product
		}
		h.audit(r, admin.AuditPriceRead, details, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"rows":     out,
			"total":    total,
			"currency": currency,
			"store_id": storeID,
		})
	}
}

type priceBatchRequest struct {
	StoreID  *string `json:"store_id"`
	Currency string  `json:"currency"`
	Prices   []struct {
		VariantID string `json:"variant_id"`
		Amount    *int64 `json:"amount"`
	} `json:"prices"`
}

// SaveBatch handles PUT /api/v1/admin/prices/batch. The body names the
// store and currency the grid was loaded for; they must match the request's
// admin scope, so a grid opened in another scope cannot write here. Every
// row is checked before anything is written; a refusal names the rows in
// error.details.rows. One audit entry; one price.upserted event per row,
// the same as the single price save.
func (h *PriceGridAdminHandler) SaveBatch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		currency := ResolveCurrencyScopeID(r)
		storeID := ResolveStoreScopeID(r)
		var req priceBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPriceBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			h.audit(r, admin.AuditPriceBatchUpdate, nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		if currency == "" || req.StoreID == nil || *req.StoreID != storeID || req.Currency != currency {
			verr := apperror.Validation("the store or currency changed since the grid was loaded; reload the page")
			h.audit(r, admin.AuditPriceBatchUpdate, nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		rows := make([]pricing.PriceBatchRow, 0, len(req.Prices))
		for _, p := range req.Prices {
			if p.Amount == nil {
				verr := apperror.Validation("amount is required on every row")
				h.audit(r, admin.AuditPriceBatchUpdate, nil, verr)
				httpshared.JSONError(w, verr)
				return
			}
			rows = append(rows, pricing.PriceBatchRow{VariantID: p.VariantID, Amount: *p.Amount})
		}
		written, err := h.batch.Apply(r.Context(), storeID, currency, rows)
		if err != nil {
			var refused *pricing.PriceBatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				ids := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"variant_id": row.VariantID, "message": row.Message})
					ids = append(ids, row.VariantID)
				}
				h.audit(r, admin.AuditPriceBatchUpdate, map[string]interface{}{"refused_variant_ids": ids, "count": len(rows)}, refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			h.audit(r, admin.AuditPriceBatchUpdate, map[string]interface{}{"count": len(rows)}, err)
			httpshared.JSONError(w, err)
			return
		}
		ids := make([]string, 0, len(written))
		for _, p := range written {
			ids = append(ids, p.VariantID)
		}
		h.audit(r, admin.AuditPriceBatchUpdate, map[string]interface{}{"variant_ids": ids, "count": len(written), "price_store_id": storeID}, nil)
		if h.bus != nil {
			for _, p := range written {
				_ = h.bus.Publish(r.Context(), event.New(pricing.EventPriceUpserted, "price.admin_batch", pricing.PriceUpsertedData{
					PriceID:   p.PriceID,
					VariantID: p.VariantID,
					ProductID: p.ProductID,
					StoreID:   storeID,
					Currency:  currency,
					Amount:    p.Amount,
				}))
			}
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"saved":       len(written),
			"variant_ids": ids,
			"price_scope": priceScopeForStore(storeID),
		})
	}
}

func (h *PriceGridAdminHandler) audit(r *http.Request, action admin.AuditAction, details map[string]interface{}, err error) {
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "variant_price",
		Details:      mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r)),
		Result:       result,
		Error:        errMsg,
	})
}
