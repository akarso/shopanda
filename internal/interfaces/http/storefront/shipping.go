package storefront

import (
	"context"
	"net/http"
	"strconv"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	catalogDomain "github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
)

// ShippingRatesHandler serves shipping rate quote endpoints.
type ShippingRatesHandler struct {
	availability *checkoutmethod.Availability
	carts        cartReader
	products     catalogDomain.ProductRepository
	variants     catalogDomain.VariantRepository
}

// cartReader loads a cart owned by the caller (PR-1992 cart weight).
type cartReader interface {
	GetCart(ctx context.Context, cartID, customerID string) (*cart.Cart, error)
}

// WithCartWeight lets the endpoint read the caller's cart (order_id is the
// cart id before the order exists) to send its weight to the shipping
// methods and return it. Without it, or when the cart is not the caller's,
// the weight is unknown.
func (h *ShippingRatesHandler) WithCartWeight(carts cartReader, products catalogDomain.ProductRepository, variants catalogDomain.VariantRepository) *ShippingRatesHandler {
	h.carts, h.products, h.variants = carts, products, variants
	return h
}

func (h *ShippingRatesHandler) cartWeight(r *http.Request, cartID string) catalogDomain.CartWeight {
	if h.carts == nil {
		return catalogDomain.CartWeight{Unknown: true}
	}
	c, err := h.carts.GetCart(r.Context(), cartID, auth.IdentityFrom(r.Context()).UserID)
	if err != nil || c == nil {
		return catalogDomain.CartWeight{Unknown: true}
	}
	return catalogapp.CartWeight(r.Context(), c, h.products, h.variants, nil, nil)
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
		// The cart subtotal after discounts (minor units) is optional. Without it the
		// min/max order total of a method cannot be checked, so those methods are shown
		// and checkout decides; send it to get only the methods that apply.
		var total *shared.Money
		if raw := r.URL.Query().Get("subtotal"); raw != "" {
			amount, perr := strconv.ParseInt(raw, 10, 64)
			if perr != nil || amount < 0 {
				httpshared.JSONError(w, apperror.Validation("subtotal must be a non-negative integer in minor units"))
				return
			}
			money, merr := shared.NewMoney(amount, currency)
			if merr != nil {
				httpshared.JSONError(w, apperror.Validation("currency is invalid"))
				return
			}
			total = &money
		}
		q := checkoutmethod.QueryFromContext(ctx, r.URL.Query().Get("country"), currency, total)
		if q.StoreCurrency != "" && q.Currency != q.StoreCurrency {
			httpshared.JSONError(w, apperror.Validation("currency must match the store currency"))
			return
		}
		options, err := h.availability.Shipping(ctx, q)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		weight := h.cartWeight(r, orderID)
		quoteReq := shipping.QuoteRequest{CartID: orderID, Currency: currency, ItemCount: itemCount,
			WeightGrams: weight.Grams, WeightKnown: !weight.Unknown}
		rates := make([]rateResponse, 0, len(options))
		for _, option := range options {
			rate, err := h.availability.Quote(ctx, q, option, quoteReq)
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

		// weight_grams counts only lines with a known weight; when
		// weight_unknown is true it is not the cart total (PR-1992).
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"rates":          rates,
			"weight_grams":   weight.Grams,
			"weight_unknown": weight.Unknown,
		})
	}
}
