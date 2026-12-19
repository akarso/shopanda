package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// txStockRepo binds stock reads and writes to the adjust transaction.
type txStockRepo interface {
	inventory.StockRepository
	WithTx(tx *sql.Tx) inventory.StockRepository
}

// InventoryAdminHandler serves inventory admin endpoints.
type InventoryAdminHandler struct {
	stock     inventory.StockRepository
	variants  catalog.VariantRepository
	products  txProductRepo
	txStarter txStarter
	auditor   *admin.Auditor
	log       logger.Logger
	bus       *event.Bus // optional; nil (the default) skips publishing — see SetBus.
	// grid and batch back the Inventory grid (PR-1972c); see WithGrid.
	grid  inventory.InventoryGridReader
	batch *admin.StockBatch
}

// NewInventoryAdminHandler creates an InventoryAdminHandler with a default auditor.
func NewInventoryAdminHandler(stock inventory.StockRepository, variants catalog.VariantRepository) *InventoryAdminHandler {
	return NewInventoryAdminHandlerWithAuditor(stock, variants, admin.NewAuditor(logger.New("info")))
}

// NewInventoryAdminHandlerWithAuditor creates an InventoryAdminHandler with a custom auditor.
func NewInventoryAdminHandlerWithAuditor(stock inventory.StockRepository, variants catalog.VariantRepository, auditor *admin.Auditor) *InventoryAdminHandler {
	if stock == nil {
		panic("InventoryAdminHandler: stock repository must not be nil")
	}
	if variants == nil {
		panic("InventoryAdminHandler: variants repository must not be nil")
	}
	if auditor == nil {
		panic("InventoryAdminHandler: auditor must not be nil")
	}
	return &InventoryAdminHandler{stock: stock, variants: variants, auditor: auditor, log: logger.New("info")}
}

// WithLogger sets the logger for the inventory.set_below_held warning.
// Nil keeps the default stdout logger.
func (h *InventoryAdminHandler) WithLogger(log logger.Logger) *InventoryAdminHandler {
	if log != nil {
		h.log = log
	}
	return h
}

// WithTxStarter wires the transaction beginner used by Adjust. The handler
// locks the product row and writes stock on that same transaction. A nil
// starter fails closed when Adjust runs. *sql.DB satisfies this.
func (h *InventoryAdminHandler) WithTxStarter(starter txStarter) *InventoryAdminHandler {
	h.txStarter = starter
	return h
}

// SetBus enables publishing inventory.EventStockUpdated on every successful
// Adjust (PR-1036: the search index's on-save subscriber listens for it).
// Left unset (nil), Adjust works exactly as before — no event, no error —
// matching how NewAuditor's own optional wiring (SetAuditLogRepository)
// behaves, and keeping every existing constructor/test call site working
// unchanged.
func (h *InventoryAdminHandler) SetBus(bus *event.Bus) {
	h.bus = bus
}

// WithProducts wires the product repository Adjust locks before SetStock.
// Nil panics. Adjust fails closed when this was not called, and when the
// repository cannot bind to the adjust transaction.
func (h *InventoryAdminHandler) WithProducts(products txProductRepo) *InventoryAdminHandler {
	if products == nil {
		panic("InventoryAdminHandler: products must not be nil")
	}
	h.products = products
	return h
}

// WithGrid wires the paged inventory grid (PR-1972c): List then takes sku,
// product, status and sort, and returns a total; batch backs SaveBatch.
// Without it List keeps the plain search listing.
func (h *InventoryAdminHandler) WithGrid(grid inventory.InventoryGridReader, batch *admin.StockBatch) *InventoryAdminHandler {
	if grid == nil || batch == nil {
		panic("InventoryAdminHandler: grid reader and batch service must not be nil")
	}
	h.grid = grid
	h.batch = batch
	return h
}

type adjustStockRequest struct {
	Quantity *int `json:"quantity"`
}

type adminInventoryItemResponse struct {
	VariantID   string `json:"variant_id"`
	ProductID   string `json:"product_id"`
	SKU         string `json:"sku"`
	ProductName string `json:"product_name"`
	VariantName string `json:"variant_name"`
	Quantity    int    `json:"quantity"`
	Reserved    int    `json:"reserved"`
	Available   int    `json:"available"`
	LowStock    bool   `json:"low_stock"`
	// Status is in_stock, low, out or backorder (PR-1972c), or untracked
	// when the product's stock is not counted (PR-1982b, grid only).
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func (h *InventoryAdminHandler) audit(r *http.Request, action admin.AuditAction, resourceID string, details map[string]interface{}, err error) {
	merged := mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r))
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "stock",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

// adjustStock locks the product row, rejects a dynamic bundle, and writes
// stock on that same transaction. Product row first, then the stock row,
// matching the mode-flip lock order. The entered number is units not yet
// sold; the store subtracts the units held at that moment (D4).
func (h *InventoryAdminHandler) adjustStock(ctx context.Context, variant *catalog.Variant, entry inventory.StockEntry) (inventory.HeldStockSet, error) {
	if h.txStarter == nil {
		return inventory.HeldStockSet{}, apperror.Internal("inventory admin: transaction starter is not configured")
	}
	if h.products == nil {
		return inventory.HeldStockSet{}, apperror.Internal("inventory admin: product repository is not configured")
	}
	txStock, ok := h.stock.(txStockRepo)
	if !ok {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: stock repository does not support transactions")
	}

	tx, err := h.txStarter.BeginTx(ctx, nil)
	if err != nil {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: begin tx: %w", err)
	}
	defer tx.Rollback()

	locker, ok := h.products.WithTx(tx).(lockingProductRepo)
	if !ok {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: product repository does not support row locks")
	}
	productType, _, stockMode, _, _, err := locker.LockTypeAndModes(ctx, variant.ProductID)
	if err != nil {
		return inventory.HeldStockSet{}, err
	}
	if productType == catalog.TypeBundle && stockMode == catalog.StockModeDynamic {
		return inventory.HeldStockSet{}, apperror.Validation(catalog.DynamicBundleStockRejectedMessage)
	}

	writer, ok := txStock.WithTx(tx).(inventory.HeldStockWriter)
	if !ok {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: stock repository cannot set stock net of holds")
	}
	sets, err := writer.SetStocksNetOfHolds(ctx, []inventory.StockEntry{entry})
	if err != nil {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: set stock: %w", err)
	}
	if len(sets) != 1 {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: set stock: got %d results, want 1", len(sets))
	}
	if err := tx.Commit(); err != nil {
		return inventory.HeldStockSet{}, fmt.Errorf("inventory admin: commit: %w", err)
	}
	return sets[0], nil
}

func toInventoryItemResponse(item inventory.InventoryListItem) adminInventoryItemResponse {
	available := item.Available()
	status := item.Status(admin.LowStockThreshold)
	resp := adminInventoryItemResponse{
		VariantID:   item.VariantID,
		ProductID:   item.ProductID,
		SKU:         item.SKU,
		ProductName: item.ProductName,
		VariantName: item.VariantName,
		Quantity:    item.Quantity,
		Reserved:    item.Reserved,
		Available:   available,
		LowStock:    status == inventory.StockStatusLow,
		Status:      string(status),
	}
	if !item.UpdatedAt.IsZero() {
		resp.UpdatedAt = item.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

// List handles GET /api/v1/admin/inventory.
func (h *InventoryAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			h.audit(r, admin.AuditStockRead, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		search := strings.TrimSpace(r.URL.Query().Get("search"))
		if h.grid != nil {
			h.listGrid(w, r, offset, limit, search)
			return
		}

		items, err := h.stock.ListInventory(r.Context(), offset, limit, search)
		if err != nil {
			h.audit(r, admin.AuditStockRead, "", map[string]interface{}{"search": search}, err)
			httpshared.JSONError(w, apperror.Internal("inventory list failed"))
			return
		}

		resp := make([]adminInventoryItemResponse, 0, len(items))
		for _, item := range items {
			resp = append(resp, toInventoryItemResponse(item))
		}
		h.audit(r, admin.AuditStockRead, "", map[string]interface{}{
			"offset": offset,
			"limit":  limit,
			"search": search,
			"count":  len(resp),
		}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"items":               resp,
			"low_stock_threshold": admin.LowStockThreshold,
		})
	}
}

// Adjust handles PUT /api/v1/admin/inventory/{variantId}.
// The quantity is the units not yet sold; the store subtracts the units held
// by active reservations (D4). Audit quantity_before/after use that same
// admin-facing number (stock plus held).
func (h *InventoryAdminHandler) Adjust() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		variantID := strings.TrimSpace(r.PathValue("variantId"))
		if variantID == "" {
			verr := apperror.Validation("variant id is required")
			h.audit(r, admin.AuditStockUpdate, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		var req adjustStockRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			h.audit(r, admin.AuditStockUpdate, variantID, nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		if req.Quantity == nil {
			verr := apperror.Validation("quantity is required")
			h.audit(r, admin.AuditStockUpdate, variantID, nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		quantity := *req.Quantity

		variant, err := h.variants.FindByID(r.Context(), variantID)
		if err != nil {
			h.audit(r, admin.AuditStockUpdate, variantID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if variant == nil {
			verr := apperror.NotFound("variant not found")
			h.audit(r, admin.AuditStockUpdate, variantID, nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		entry, err := inventory.NewStockEntry(variantID, quantity)
		if err != nil {
			verr := apperror.Validation(err.Error())
			h.audit(r, admin.AuditStockUpdate, variantID, map[string]interface{}{
				"quantity_after": quantity,
			}, verr)
			httpshared.JSONError(w, verr)
			return
		}

		set, err := h.adjustStock(r.Context(), variant, entry)
		if err != nil {
			details := map[string]interface{}{"quantity_after": quantity}
			if apperror.Is(err, apperror.CodeValidation) || apperror.Is(err, apperror.CodeNotFound) {
				h.audit(r, admin.AuditStockUpdate, variantID, nil, err)
				httpshared.JSONError(w, err)
				return
			}
			h.audit(r, admin.AuditStockUpdate, variantID, details, err)
			httpshared.JSONError(w, apperror.Internal("inventory update failed"))
			return
		}
		if set.BelowHeld() {
			h.log.Warn("inventory.set_below_held", map[string]interface{}{
				"variant_id": variantID,
				"sku":        variant.SKU,
				"entered":    set.Entered,
				"held":       set.Held,
				"source":     "admin",
			})
		}

		auditDetails := map[string]interface{}{
			"sku":             variant.SKU,
			"quantity_before": set.Before + set.Held,
			"quantity_after":  set.Quantity + set.Held,
			"held":            set.Held,
		}
		if set.BelowHeld() {
			auditDetails["quantity_entered"] = set.Entered
		}
		h.audit(r, admin.AuditStockUpdate, variantID, auditDetails, nil)

		if h.bus != nil {
			_ = h.bus.Publish(r.Context(), event.New(inventory.EventStockUpdated, "inventory.admin", inventory.StockUpdatedData{
				ProductID: variant.ProductID,
				VariantID: variant.ID,
				SKU:       variant.SKU,
				OnHand:    inventory.Qty(set.Quantity),
			}))
		}

		item, err := h.stock.GetInventoryItem(r.Context(), variantID)
		if err != nil {
			h.audit(r, admin.AuditStockUpdate, variantID, auditDetails, err)
			httpshared.JSONError(w, apperror.Internal("inventory read failed"))
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"item":                toInventoryItemResponse(item),
			"low_stock_threshold": admin.LowStockThreshold,
		})
	}
}

// maxInventoryFilterRunes caps the search, sku and product filters.
const maxInventoryFilterRunes = 100

// maxStockBatchBodyBytes fits inventory.MaxStockBatchRows rows with room.
const maxStockBatchBodyBytes = 64 << 10

// listGrid serves List with the grid reader: sku, product, status and sort
// filters, and the total the filters match (PR-1972c).
func (h *InventoryAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int, search string) {
	q := r.URL.Query()
	filter := inventory.InventoryGridFilter{Search: search, LowThreshold: admin.LowStockThreshold, Offset: offset, Limit: limit}
	refuse := func(err error) {
		verr := apperror.Validation(err.Error())
		h.audit(r, admin.AuditStockRead, "", nil, verr)
		httpshared.JSONError(w, verr)
	}
	for _, f := range []struct {
		key  string
		dest *string
	}{{"search", &filter.Search}, {"sku", &filter.SKU}, {"product", &filter.Product}} {
		v := strings.TrimSpace(q.Get(f.key))
		if utf8.RuneCountInString(v) > maxInventoryFilterRunes {
			refuse(fmt.Errorf("%s must be at most %d characters", f.key, maxInventoryFilterRunes))
			return
		}
		*f.dest = v
	}
	status, err := inventory.ParseStockStatus(strings.TrimSpace(q.Get("status")))
	if err != nil {
		refuse(err)
		return
	}
	filter.Status = status
	sortBy, desc, err := inventory.ParseInventorySort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		refuse(err)
		return
	}
	filter.Sort, filter.Desc = sortBy, desc

	items, err := h.grid.ListInventoryGrid(r.Context(), filter)
	if err != nil {
		h.audit(r, admin.AuditStockRead, "", nil, err)
		httpshared.JSONError(w, apperror.Internal("inventory list failed"))
		return
	}
	total, err := h.grid.CountInventoryGrid(r.Context(), filter)
	if err != nil {
		h.audit(r, admin.AuditStockRead, "", nil, err)
		httpshared.JSONError(w, apperror.Internal("inventory list failed"))
		return
	}
	resp := make([]adminInventoryItemResponse, 0, len(items))
	for _, item := range items {
		resp = append(resp, toInventoryItemResponse(item))
	}
	details := map[string]interface{}{"offset": offset, "limit": limit, "count": len(resp)}
	for k, v := range map[string]string{"search": filter.Search, "sku": filter.SKU, "product": filter.Product, "status": string(filter.Status)} {
		if v != "" {
			details[k] = v
		}
	}
	details["sort"] = strings.TrimSpace(q.Get("sort"))
	h.audit(r, admin.AuditStockRead, "", details, nil)
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"items":               resp,
		"total":               total,
		"low_stock_threshold": admin.LowStockThreshold,
	})
}

type stockBatchRequest struct {
	Items []struct {
		VariantID      string `json:"variant_id"`
		OnHand         *int   `json:"on_hand"`
		ExpectedOnHand *int   `json:"expected_on_hand"`
	} `json:"items"`
}

// SaveBatch handles PUT /api/v1/admin/inventory/batch (PR-1972c). Each row
// gives the new on hand and the on hand the page showed. Every row is
// checked before anything is written. A row whose stock changed since the
// page loaded is a conflict (409); other refusals are 422. Either way
// error.details.rows names the rows (with current_on_hand on a conflict)
// and nothing is written. One audit entry; one inventory.stock.updated
// event per saved row, as the single adjust publishes.
func (h *InventoryAdminHandler) SaveBatch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.batch == nil {
			err := apperror.Internal("inventory admin: batch save is not configured")
			h.audit(r, admin.AuditStockBatchUpdate, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}
		var req stockBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStockBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			h.audit(r, admin.AuditStockBatchUpdate, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		rows := make([]inventory.StockBatchRow, 0, len(req.Items))
		for _, it := range req.Items {
			if it.OnHand == nil || it.ExpectedOnHand == nil {
				verr := apperror.Validation("on_hand and expected_on_hand are required on every row")
				h.audit(r, admin.AuditStockBatchUpdate, "", nil, verr)
				httpshared.JSONError(w, verr)
				return
			}
			rows = append(rows, inventory.StockBatchRow{VariantID: it.VariantID, OnHand: *it.OnHand, ExpectedOnHand: *it.ExpectedOnHand})
		}
		written, err := h.batch.Apply(r.Context(), rows)
		if err != nil {
			var refused *inventory.StockBatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				ids := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					entry := map[string]interface{}{"variant_id": row.VariantID, "message": row.Message}
					if row.CurrentOnHand != nil {
						entry["current_on_hand"] = *row.CurrentOnHand
					}
					list = append(list, entry)
					ids = append(ids, row.VariantID)
				}
				h.audit(r, admin.AuditStockBatchUpdate, "", map[string]interface{}{"refused_variant_ids": ids, "count": len(rows)}, refused)
				appErr := apperror.Validation(refused.Error())
				if refused.Conflict() {
					appErr = apperror.Conflict(refused.Error())
				}
				httpshared.JSONError(w, appErr.WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			h.audit(r, admin.AuditStockBatchUpdate, "", map[string]interface{}{"count": len(rows)}, err)
			httpshared.JSONError(w, err)
			return
		}
		changes := make([]interface{}, 0, len(written))
		ids := make([]string, 0, len(written))
		for _, wr := range written {
			set := wr.Set
			change := map[string]interface{}{
				"variant_id":      set.VariantID,
				"sku":             wr.SKU,
				"quantity_before": set.Before + set.Held,
				"quantity_after":  set.Quantity + set.Held,
				"held":            set.Held,
			}
			if set.BelowHeld() {
				change["quantity_entered"] = set.Entered
				h.log.Warn("inventory.set_below_held", map[string]interface{}{
					"variant_id": set.VariantID,
					"sku":        wr.SKU,
					"entered":    set.Entered,
					"held":       set.Held,
					"source":     "admin_batch",
				})
			}
			changes = append(changes, change)
			ids = append(ids, set.VariantID)
		}
		h.audit(r, admin.AuditStockBatchUpdate, "", map[string]interface{}{"count": len(written), "variant_ids": ids, "changes": changes}, nil)
		if h.bus != nil {
			for _, wr := range written {
				_ = h.bus.Publish(r.Context(), event.New(inventory.EventStockUpdated, "inventory.admin_batch", inventory.StockUpdatedData{
					ProductID: wr.ProductID,
					VariantID: wr.Set.VariantID,
					SKU:       wr.SKU,
					OnHand:    inventory.Qty(wr.Set.Quantity),
				}))
			}
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"saved": len(written), "variant_ids": ids})
	}
}
