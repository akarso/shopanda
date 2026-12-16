package storefront

import (
	"context"
	"fmt"
	"net/http"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// OrderHandler handles order read endpoints.
type OrderHandler struct {
	orders     order.OrderRepository
	extensions extensionapp.ValueAPI
	log        logger.Logger
}

// NewOrderHandler creates an OrderHandler.
func NewOrderHandler(orders order.OrderRepository, extensions extensionapp.ValueAPI) *OrderHandler {
	if orders == nil {
		panic("http: order repository must not be nil")
	}
	return &OrderHandler{orders: orders, extensions: extensions}
}

// WithLog attaches a logger for soft per-field extension decode failures.
func (h *OrderHandler) WithLog(log logger.Logger) *OrderHandler {
	if h != nil && log != nil {
		h.log = log
	}
	return h
}

func (h *OrderHandler) softFieldError(orderID string) extensionapp.SoftFieldError {
	if h == nil || h.log == nil {
		return nil
	}
	return func(code string, fieldErr error) {
		h.log.Error("storefront.order_json_extension_field_failed", fieldErr, map[string]interface{}{
			"order_id":   orderID,
			"field_code": code,
		})
	}
}

// Get handles GET /api/v1/orders/{orderId}.
func (h *OrderHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		orderID := r.PathValue("orderId")
		if orderID == "" {
			httpshared.JSONError(w, apperror.Validation("order id is required"))
			return
		}

		customerID := auth.IdentityFrom(r.Context()).UserID

		o, err := h.orders.FindByID(r.Context(), orderID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if o == nil {
			httpshared.JSONError(w, apperror.NotFound("order not found"))
			return
		}
		if o.CustomerID != customerID {
			httpshared.JSONError(w, apperror.Forbidden("order not found"))
			return
		}

		resp, err := ToOrderResponseWithFieldErrors(r.Context(), h.extensions, o, h.softFieldError(o.ID))
		if err != nil {
			httpshared.JSONError(w, extensionapp.MapValueError(err))
			return
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"order": resp,
		})
	}
}

// List handles GET /api/v1/orders.
func (h *OrderHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		customerID := auth.IdentityFrom(r.Context()).UserID

		orders, err := h.orders.FindByCustomerID(r.Context(), customerID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		out := make([]OrderResponse, 0, len(orders))
		for i := range orders {
			resp, err := ToOrderResponseWithFieldErrors(r.Context(), h.extensions, &orders[i], h.softFieldError(orders[i].ID))
			if err != nil {
				httpshared.JSONError(w, extensionapp.MapValueError(err))
				return
			}
			out = append(out, resp)
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"orders": out,
		})
	}
}

// ── response types ──────────────────────────────────────────────────────

// OrderResponse is the order JSON (storefront and admin). total_amount is the
// goods NET total, after line discounts (PR-1917, D6): subtotal_amount (gross,
// Σ unit_price × quantity) − discount_amount. PR-1913 (D7): tax_amount
// includes shipping_tax_amount; grand_total = total_amount + shipping_amount +
// fee_amount + tax_amount; payable_amount = grand_total − store_credit_applied
// (the amount charged). PR-1927: fee_amount is the total of the plugin
// pricing fee adjustments (net; core tax does not tax fees).
type OrderResponse struct {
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
	// TaxIncluded (PR-1913g): the lines were priced with VAT inside
	// unit_price and discount_amount. The amounts above keep their meaning
	// (total_amount is still the goods net).
	TaxIncluded bool   `json:"tax_included"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func ToOrderResponse(ctx context.Context, extensions extensionapp.ValueAPI, o *order.Order) (OrderResponse, error) {
	return ToOrderResponseWithFieldErrors(ctx, extensions, o, nil)
}

// ToOrderResponseWithFieldErrors is ToOrderResponse with SoftFieldError for
// per-field APIValue failures (JSON order path).
func ToOrderResponseWithFieldErrors(ctx context.Context, extensions extensionapp.ValueAPI, o *order.Order, onFieldErr extensionapp.SoftFieldError) (OrderResponse, error) {
	orderItems := o.Items()
	variantIDs := make([]string, len(orderItems))
	for i, item := range orderItems {
		variantIDs[i] = item.VariantID
	}
	extByVariant, err := orderItemExtensionsMap(ctx, extensions, o.ID, variantIDs, onFieldErr)
	if err != nil {
		return OrderResponse{}, err
	}

	items := make([]orderItemResp, 0, len(orderItems))
	for _, item := range orderItems {
		items = append(items, orderItemResp{
			VariantID:      item.VariantID,
			SKU:            item.SKU,
			Name:           item.Name,
			Quantity:       item.Quantity,
			UnitPrice:      item.UnitPrice.Amount(),
			DiscountAmount: item.Discount().Amount(),
			BackorderedQty: item.BackorderedQty,
			Currency:       item.UnitPrice.Currency(),
			Extensions:     orderItemExtensionsFromMap(extByVariant, item.VariantID),
		})
	}
	subtotal, err := o.Subtotal()
	if err != nil {
		return OrderResponse{}, fmt.Errorf("order response: subtotal: %w", err)
	}
	grand, err := o.GrandTotal()
	if err != nil {
		return OrderResponse{}, fmt.Errorf("order response: grand total: %w", err)
	}
	payable, err := o.PayableAmount()
	if err != nil {
		return OrderResponse{}, fmt.Errorf("order response: payable amount: %w", err)
	}
	return OrderResponse{
		ID:                 o.ID,
		CustomerID:         o.CustomerID,
		Status:             o.Status(),
		Currency:           o.Currency,
		Items:              items,
		SubtotalAmount:     subtotal.Amount(),
		DiscountAmount:     subtotal.Amount() - o.TotalAmount.Amount(),
		TotalAmount:        o.TotalAmount.Amount(),
		ShippingAmount:     o.ShippingAmount.Amount(),
		ShippingTaxAmount:  o.ShippingTaxAmount.Amount(),
		FeeAmount:          o.FeeAmount.Amount(),
		TaxAmount:          o.TaxAmount.Amount(),
		GrandTotal:         grand.Amount(),
		StoreCreditApplied: o.StoreCreditApplied.Amount(),
		PayableAmount:      payable.Amount(),
		TaxIncluded:        o.TaxIncluded(),
		CreatedAt:          o.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:          o.UpdatedAt.UTC().Format(time.RFC3339),
	}, nil
}
