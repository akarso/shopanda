package storefront

import (
	"context"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type activeCheckoutCart interface {
	GetActiveCartByCustomer(context.Context, string) (*cart.Cart, error)
}

type checkoutSubtotalPreview interface {
	PreviewCheckoutSubtotal(context.Context, *cart.Cart, string) (*shared.Money, error)
}

type paymentMethodResponse struct {
	Code         string   `json:"code"`
	Title        string   `json:"title"`
	Instructions []string `json:"instructions,omitempty"`
}

// PaymentMethods lists the options for the authenticated shopper's active cart.
func PaymentMethods(availability *checkoutmethod.Availability, carts activeCheckoutCart, pricing checkoutSubtotalPreview) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		country := strings.TrimSpace(r.URL.Query().Get("country"))
		if country != "" {
			var err error
			country, err = order.ValidateDestinationCountry(country)
			if err != nil {
				httpshared.JSONError(w, apperror.Validation("country must be a 2-letter ISO code"))
				return
			}
		}

		currentCart, err := carts.GetActiveCartByCustomer(ctx, storefrontCustomerID(r))
		if err != nil && !apperror.Is(err, apperror.CodeNotFound) {
			httpshared.JSONError(w, err)
			return
		}
		query := checkoutmethod.QueryFromContext(ctx, country, "", nil)
		if currentCart != nil {
			pricingCountry := country
			if st := store.FromContext(ctx); st != nil && pricingCountry == "" {
				pricingCountry = st.Country
			}
			query.Currency = currentCart.Currency
			query.Total, err = pricing.PreviewCheckoutSubtotal(ctx, currentCart, pricingCountry)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
		}
		options, err := availability.Payment(ctx, query)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		methods := make([]paymentMethodResponse, 0, len(options))
		for _, option := range options {
			methods = append(methods, paymentMethodResponse{
				Code: string(option.Code), Title: option.Title, Instructions: option.Instructions(),
			})
		}
		w.Header().Set("Cache-Control", "private, no-store")
		httpshared.JSON(w, http.StatusOK, methods)
	}
}
