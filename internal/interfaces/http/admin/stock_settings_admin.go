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
// (PR-1982: backorders; PR-1983: zero stock display; PR-1984: back-in-stock
// reminder; PR-1982b: stock tracking).
type StockSettingsAdminHandler struct {
	rules    stockRulesService
	products catalog.ProductRepository
	auditor  *admin.Auditor
	waiting  backInStockWaiting
}

// backInStockWaiting counts a product's open back-in-stock subscriptions
// (PR-1984).
type backInStockWaiting interface {
	Waiting(ctx context.Context, productID string) (inventory.BackInStockWaiting, error)
}

// WithBackInStockWaiting adds the waiting subscription counts to the
// product stock settings response. Nil leaves them out.
func (h *StockSettingsAdminHandler) WithBackInStockWaiting(w backInStockWaiting) *StockSettingsAdminHandler {
	h.waiting = w
	return h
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
	// ZeroStockDisplay is "hide", "out_of_stock" or "show_zero" (PR-1983).
	// Empty on PUT keeps the stored value.
	ZeroStockDisplay string `json:"zero_stock_display,omitempty"`
	// BackInStock is the reminder switch (PR-1984). Omitted on PUT keeps
	// the stored value.
	BackInStock *bool `json:"back_in_stock,omitempty"`
	// TrackStock is the shop default for counting stock (PR-1982b).
	// Omitted on PUT keeps the stored value.
	TrackStock *bool `json:"track_stock,omitempty"`
	// InStockFilter is "show", "hide" or "on": the storefront "In stock
	// only" filter (PR-1983c). Empty on PUT keeps the stored value.
	InStockFilter string `json:"in_stock_filter,omitempty"`
}

type productStockSettingsBody struct {
	// Backorders is "" (use shop setting), "allow", or "refuse".
	Backorders     string `json:"backorders"`
	BackorderLimit *int   `json:"backorder_limit"`
	// ZeroStockDisplay is "" (use shop setting), "hide", "out_of_stock" or
	// "show_zero" (PR-1983). PUT replaces all fields: missing = use shop.
	ZeroStockDisplay string `json:"zero_stock_display"`
	// BackInStock is "" (use shop setting) or "off" (PR-1984).
	BackInStock string `json:"back_in_stock"`
	// TrackStock is "" (use shop setting), "on" or "off" (PR-1982b).
	TrackStock string `json:"track_stock"`
}

func shopStockSettingsJSON(s appinventory.ShopStockSettings) shopStockSettingsBody {
	mode := inventory.BackorderRefuse
	if s.Backorders {
		mode = inventory.BackorderAllow
	}
	bis := s.BackInStock
	track := s.TrackStock
	return shopStockSettingsBody{Backorders: string(mode), ZeroStockDisplay: string(s.ZeroStockDisplay), BackInStock: &bis, TrackStock: &track, InStockFilter: string(s.InStockFilter)}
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
		display := inventory.ZeroStockDisplay(strings.TrimSpace(body.ZeroStockDisplay))
		if display != inventory.ZeroStockInherit {
			if err := inventory.ValidateShopZeroStockDisplay(display); err != nil {
				httpshared.JSONError(w, apperror.Validation(err.Error()))
				return
			}
		}
		filter := inventory.InStockFilterMode(strings.TrimSpace(body.InStockFilter))
		if filter != "" {
			if err := inventory.ValidateInStockFilter(filter); err != nil {
				httpshared.JSONError(w, apperror.Validation(err.Error()))
				return
			}
		}
		current, err := h.rules.Shop(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		shop := appinventory.ShopStockSettings{
			Backorders:       mode == inventory.BackorderAllow,
			ZeroStockDisplay: display,
			BackInStock:      current.BackInStock,
			TrackStock:       current.TrackStock,
			InStockFilter:    filter,
		}
		if body.BackInStock != nil {
			shop.BackInStock = *body.BackInStock
		}
		if body.TrackStock != nil {
			shop.TrackStock = *body.TrackStock
		}
		err = h.rules.SaveShop(r.Context(), shop)
		h.audit(r, admin.AuditSettingsChange, "stock_settings", "", map[string]interface{}{
			"backorders":         string(mode),
			"zero_stock_display": string(display),
			"back_in_stock":      shop.BackInStock,
			"track_stock":        shop.TrackStock,
			"in_stock_filter":    string(filter),
		}, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		saved, err := h.rules.Shop(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, shopStockSettingsJSON(saved))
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
		out := map[string]interface{}{
			"backorders":         string(own.Backorders),
			"backorder_limit":    own.BackorderLimit,
			"zero_stock_display": string(own.ZeroStockDisplay),
			"back_in_stock":      string(own.BackInStock),
			"track_stock":        string(own.TrackStock),
			"shop":               shopStockSettingsJSON(shop),
		}
		if h.waiting != nil {
			waiting, err := h.waiting.Waiting(r.Context(), productID)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
			out["back_in_stock_waiting"] = map[string]int{"confirmed": waiting.Confirmed, "pending": waiting.Pending}
		}
		httpshared.JSON(w, http.StatusOK, out)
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
			ProductID:        productID,
			Backorders:       inventory.BackorderMode(strings.TrimSpace(body.Backorders)),
			BackorderLimit:   body.BackorderLimit,
			ZeroStockDisplay: inventory.ZeroStockDisplay(strings.TrimSpace(body.ZeroStockDisplay)),
			BackInStock:      inventory.BackInStockMode(strings.TrimSpace(body.BackInStock)),
			TrackStock:       inventory.TrackStockMode(strings.TrimSpace(body.TrackStock)),
		}
		if err := settings.Validate(); err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		err := h.rules.SaveProduct(r.Context(), settings)
		h.audit(r, admin.AuditProductUpdate, "product", productID, map[string]interface{}{
			"backorders":         string(settings.Backorders),
			"backorder_limit":    settings.BackorderLimit,
			"zero_stock_display": string(settings.ZeroStockDisplay),
			"back_in_stock":      string(settings.BackInStock),
			"track_stock":        string(settings.TrackStock),
		}, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"backorders":         string(settings.Backorders),
			"backorder_limit":    settings.BackorderLimit,
			"zero_stock_display": string(settings.ZeroStockDisplay),
			"back_in_stock":      string(settings.BackInStock),
			"track_stock":        string(settings.TrackStock),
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
