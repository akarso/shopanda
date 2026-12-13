package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/admin"
	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// stockRulesService is what StockSettingsAdminHandler needs from
// appinventory.StockRules.
type stockRulesService interface {
	Shop(ctx context.Context) (appinventory.ShopStockSettings, error)
	SaveShop(ctx context.Context, shop appinventory.ShopStockSettings) error
	Product(ctx context.Context, productID string) (inventory.ProductStockSettings, error)
	SaveProduct(ctx context.Context, settings inventory.ProductStockSettings) error
}

// StockSettingsAdminHandler serves the shop and product stock rules
// (PR-1982: backorders).
type StockSettingsAdminHandler struct {
	rules    stockRulesService
	products catalog.ProductRepository
	auditor  *admin.Auditor
}

// NewStockSettingsAdminHandler returns the handler. All arguments are required.
func NewStockSettingsAdminHandler(rules stockRulesService, products catalog.ProductRepository, auditor *admin.Auditor) *StockSettingsAdminHandler {
	if rules == nil || products == nil || auditor == nil {
		panic("http: stock settings admin needs rules, products, and auditor")
	}
	return &StockSettingsAdminHandler{rules: rules, products: products, auditor: auditor}
}

type shopStockSettingsBody struct {
	Backorders string `json:"backorders"`
}

type productStockSettingsBody struct {
	// Backorders is "" (use shop setting), "allow", or "refuse".
	Backorders     string `json:"backorders"`
	BackorderLimit *int   `json:"backorder_limit"`
}

func shopStockSettingsJSON(s appinventory.ShopStockSettings) shopStockSettingsBody {
	mode := inventory.BackorderRefuse
	if s.Backorders {
		mode = inventory.BackorderAllow
	}
	return shopStockSettingsBody{Backorders: string(mode)}
}

// GetShop handles GET /api/v1/admin/stock-settings.
func (h *StockSettingsAdminHandler) GetShop() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shop, err := h.rules.Shop(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, shopStockSettingsJSON(shop))
	}
}

// UpdateShop handles PUT /api/v1/admin/stock-settings.
func (h *StockSettingsAdminHandler) UpdateShop() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body shopStockSettingsBody
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		mode := inventory.BackorderMode(strings.TrimSpace(body.Backorders))
		if mode != inventory.BackorderAllow && mode != inventory.BackorderRefuse {
			httpshared.JSONError(w, apperror.Validation(`backorders must be "allow" or "refuse"`))
			return
		}
		shop := appinventory.ShopStockSettings{Backorders: mode == inventory.BackorderAllow}
		err := h.rules.SaveShop(r.Context(), shop)
		h.audit(r, admin.AuditSettingsChange, "stock_settings", "", map[string]interface{}{"backorders": string(mode)}, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, shopStockSettingsJSON(shop))
	}
}

// GetProduct handles GET /api/v1/admin/products/{id}/stock-settings.
func (h *StockSettingsAdminHandler) GetProduct() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		productID, ok := h.productFromPath(w, r)
		if !ok {
			return
		}
		own, err := h.rules.Product(r.Context(), productID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		shop, err := h.rules.Shop(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"backorders":      string(own.Backorders),
			"backorder_limit": own.BackorderLimit,
			"shop":            shopStockSettingsJSON(shop),
		})
	}
}

// UpdateProduct handles PUT /api/v1/admin/products/{id}/stock-settings.
func (h *StockSettingsAdminHandler) UpdateProduct() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		productID, ok := h.productFromPath(w, r)
		if !ok {
			return
		}
		var body productStockSettingsBody
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		settings := inventory.ProductStockSettings{
			ProductID:      productID,
			Backorders:     inventory.BackorderMode(strings.TrimSpace(body.Backorders)),
			BackorderLimit: body.BackorderLimit,
		}
		if err := settings.Validate(); err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		err := h.rules.SaveProduct(r.Context(), settings)
		h.audit(r, admin.AuditProductUpdate, "product", productID, map[string]interface{}{
			"backorders":      string(settings.Backorders),
			"backorder_limit": settings.BackorderLimit,
		}, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"backorders":      string(settings.Backorders),
			"backorder_limit": settings.BackorderLimit,
		})
	}
}

func (h *StockSettingsAdminHandler) productFromPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	productID := strings.TrimSpace(r.PathValue("id"))
	if productID == "" {
		httpshared.JSONError(w, apperror.Validation("product id is required"))
		return "", false
	}
	product, err := h.products.FindByID(r.Context(), productID)
	if err != nil {
		httpshared.JSONError(w, err)
		return "", false
	}
	if product == nil {
		httpshared.JSONError(w, apperror.NotFound("product not found"))
		return "", false
	}
	return product.ID, true
}

func (h *StockSettingsAdminHandler) audit(r *http.Request, action admin.AuditAction, resourceType, resourceID string, details map[string]interface{}, err error) {
	entry := admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Details:      details,
		Result:       "success",
	}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}
