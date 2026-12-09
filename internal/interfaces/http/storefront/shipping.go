package storefront

import (
	"net/http"
	"strconv"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// ShippingRatesHandler serves shipping rate quote endpoints.
type ShippingRatesHandler struct {
	availability *checkoutmethod.Availability
}

// NewShippingRatesHandler resolves registered shipping methods for each request.
func NewShippingRatesHandler(availability *checkoutmethod.Availability) *ShippingRatesHandler {
	if availability == nil {
		panic("http: shipping availability is required")
	}
	return &ShippingRatesHandler{availability: availability}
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

		ctx := r.Context()
		q := checkoutmethod.QueryFromContext(ctx, r.URL.Query().Get("country"), currency, nil)
		if q.StoreCurrency != "" && q.Currency != q.StoreCurrency {
			httpshared.JSONError(w, apperror.Validation("currency must match the store currency"))
			return
		}
		options, err := h.availability.Shipping(ctx, q)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		rates := make([]rateResponse, 0, len(options))
		for _, option := range options {
			rate, err := h.availability.Quote(ctx, q, option, shipping.QuoteRequest{CartID: orderID, Currency: currency, ItemCount: itemCount})
			if err != nil {
				continue
			}
			rates = append(rates, rateResponse{
				Method:      string(option.Code),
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
