package storefront

import (
	"encoding/json"
	"net/http"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
)

// CheckoutHandler handles checkout HTTP endpoints.
type CheckoutHandler struct {
	svc        *checkoutApp.Service
	extensions extensionapp.ValueAPI
}

// NewCheckoutHandler creates a CheckoutHandler.
func NewCheckoutHandler(svc *checkoutApp.Service, extensions extensionapp.ValueAPI) *CheckoutHandler {
	if svc == nil {
		panic("http: checkout service must not be nil")
	}
	return &CheckoutHandler{svc: svc, extensions: extensions}
}

// ── request / response types ────────────────────────────────────────────

type checkoutRequest struct {
	CartID            string                 `json:"cart_id"`
	ContactEmail      string                 `json:"contact_email"`
	PaymentMethod     string                 `json:"payment_method"`
	ShippingMethod    string                 `json:"shipping_method"`
	Address           checkoutAddressRequest `json:"address"`
	StoreCreditAmount int64                  `json:"store_credit_amount"`
}

type checkoutAddressRequest struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Street    string `json:"street"`
	City      string `json:"city"`
	Postcode  string `json:"postcode"`
	Country   string `json:"country"`
}

type checkoutOrderResponse struct {
	ID                 string            `json:"id"`
	CustomerID         string            `json:"customer_id"`
	Status             order.OrderStatus `json:"status"`
	Currency           string            `json:"currency"`
	Items              []orderItemResp   `json:"items"`
	SubtotalAmount     int64             `json:"subtotal_amount"`
	DiscountAmount     int64             `json:"discount_amount"`
	TotalAmount        int64             `json:"total_amount"`
	ShippingAmount     int64             `json:"shipping_amount"`
	ShippingTaxAmount  int64             `json:"shipping_tax_amount"`
	FeeAmount          int64             `json:"fee_amount"`
	TaxAmount          int64             `json:"tax_amount"`
	GrandTotal         int64             `json:"grand_total"`
	StoreCreditApplied int64             `json:"store_credit_applied"`
	PayableAmount      int64             `json:"payable_amount"`
	CreatedAt          string            `json:"created_at"`
}

type orderItemResp struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Quantity  int    `json:"quantity"`
	UnitPrice int64  `json:"unit_price"`
	// DiscountAmount is the line discount (PR-1917); the line net is
	// unit_price × quantity − discount_amount.
	DiscountAmount int64                       `json:"discount_amount"`
	Currency       string                      `json:"currency"`
	Extensions     []cartItemExtensionResponse `json:"extensions,omitempty"`
	// BackorderedQty is how many units were sold below zero stock
	// (PR-1982). Omitted when none.
	BackorderedQty int `json:"backordered_qty,omitempty"`
}

// ── handler ─────────────────────────────────────────────────────────────

// StartCheckout handles POST /api/v1/checkout.
func (h *CheckoutHandler) StartCheckout() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req checkoutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}

		if req.CartID == "" {
			httpshared.JSONError(w, apperror.Validation("cart_id is required"))
			return
		}

		customerID := auth.IdentityFrom(r.Context()).UserID

		// Guest contact_email rules are enforced in checkout.Service.StartCheckout.
		cctx, err := h.svc.StartCheckout(r.Context(), req.CartID, customerID, checkoutApp.Input{
			ContactEmail:      req.ContactEmail,
			PaymentMethod:     req.PaymentMethod,
			ShippingMethod:    req.ShippingMethod,
			StoreCreditAmount: req.StoreCreditAmount,
			Address: checkoutApp.Address{
				FirstName: req.Address.FirstName,
				LastName:  req.Address.LastName,
				Street:    req.Address.Street,
				City:      req.Address.City,
				Postcode:  req.Address.Postcode,
				Country:   req.Address.Country,
			},
		})
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		orderResp, err := ToOrderResponse(r.Context(), h.extensions, cctx.Order)
		if err != nil {
			httpshared.JSONError(w, extensionapp.MapValueError(err))
			return
		}

		payable, err := cctx.Order.PayableAmount()
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "payable amount failed", err))
			return
		}

		resp := map[string]interface{}{
			"order": checkoutOrderResponse{
				ID:                 cctx.Order.ID,
				CustomerID:         cctx.Order.CustomerID,
				Status:             cctx.Order.Status(),
				Currency:           cctx.Order.Currency,
				Items:              orderResp.Items,
				SubtotalAmount:     orderResp.SubtotalAmount,
				DiscountAmount:     orderResp.DiscountAmount,
				TotalAmount:        cctx.Order.TotalAmount.Amount(),
				ShippingAmount:     orderResp.ShippingAmount,
				ShippingTaxAmount:  orderResp.ShippingTaxAmount,
				FeeAmount:          orderResp.FeeAmount,
				TaxAmount:          orderResp.TaxAmount,
				GrandTotal:         orderResp.GrandTotal,
				StoreCreditApplied: cctx.Order.StoreCreditApplied.Amount(),
				PayableAmount:      payable.Amount(),
				CreatedAt:          cctx.Order.CreatedAt.UTC().Format(time.RFC3339),
			},
		}

		// Include payment metadata for async providers (e.g. Stripe).
		if cs, ok := cctx.GetMeta("client_secret"); ok {
			resp["payment"] = map[string]interface{}{
				"client_secret": cs,
			}
		}

		httpshared.JSON(w, http.StatusCreated, resp)
	}
}
