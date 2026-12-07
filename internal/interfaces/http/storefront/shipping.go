package storefront

import (
	"net/http"
	"strconv"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// ShippingRatesHandler serves shipping rate quote endpoints.
type ShippingRatesHandler struct {
	providers []shipping.Provider
	registry  *shipping.ProviderRegistry
}

// NewShippingRatesHandler creates a ShippingRatesHandler with the given providers.
func NewShippingRatesHandler(providers ...shipping.Provider) *ShippingRatesHandler {
	if len(providers) == 0 {
		panic("http: at least one shipping provider is required")
	}
	return &ShippingRatesHandler{providers: providers}
}

// NewRegistryShippingRatesHandler resolves registered shipping methods for each request.
func NewRegistryShippingRatesHandler(reg *shipping.ProviderRegistry) *ShippingRatesHandler {
	if reg == nil {
		panic("http: shipping provider registry is required")
	}
	return &ShippingRatesHandler{registry: reg}
}

type rateResponse struct {
	Method      string `json:"method"`
	ProviderRef string `json:"provider_ref"`
	Cost        int64  `json:"cost"`
	Currency    string `json:"currency"`
	Label       string `json:"label"`
}

// List handles GET /api/v1/shipping/rates.
func (h *ShippingRatesHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		orderID := r.URL.Query().Get("order_id")
		if orderID == "" {
			httpshared.JSONError(w, apperror.Validation("order_id is required"))
			return
		}

		currency := r.URL.Query().Get("currency")
		if currency == "" {
			httpshared.JSONError(w, apperror.Validation("currency is required"))
			return
		}

		itemCountStr := r.URL.Query().Get("item_count")
		if itemCountStr == "" {
			httpshared.JSONError(w, apperror.Validation("item_count is required"))
			return
		}
		itemCount, err := strconv.Atoi(itemCountStr)
		if err != nil || itemCount < 1 {
			httpshared.JSONError(w, apperror.Validation("item_count must be a positive integer"))
			return
		}

		providers := h.providers
		if h.registry != nil {
			providers = h.registry.EnabledProviders()
		}
		rates := make([]rateResponse, 0, len(providers))
		for _, p := range providers {
			req := shipping.QuoteRequest{CartID: orderID, Currency: currency, ItemCount: itemCount}
			if h.registry != nil {
				req.Fields = h.registry.DefaultFields(p.Method())
			}
			rate, err := p.CalculateRate(r.Context(), req)
			if err != nil {
				continue
			}
			rates = append(rates, rateResponse{
				Method:      string(p.Method()),
				ProviderRef: rate.ProviderRef,
				Cost:        rate.Cost.Amount(),
				Currency:    rate.Cost.Currency(),
				Label:       rate.Label,
			})
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"rates": rates,
		})
	}
}
