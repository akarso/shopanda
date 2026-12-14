package storefront

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/infrastructure/manualpay"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
)

type paymentMethodCart struct{ cart *cart.Cart }

func (c paymentMethodCart) GetActiveCartByCustomer(_ context.Context, customerID string) (*cart.Cart, error) {
	if c.cart == nil || c.cart.CustomerID != customerID {
		return nil, apperror.NotFound("no active cart")
	}
	return c.cart, nil
}

func (c paymentMethodCart) GetCart(ctx context.Context, cartID, customerID string) (*cart.Cart, error) {
	if c.cart == nil || c.cart.ID != cartID {
		return nil, apperror.NotFound("cart not found")
	}
	if c.cart.CustomerID != customerID {
		return nil, apperror.Forbidden("cannot access another customer's cart")
	}
	return c.cart, nil
}

type paymentMethodSubtotal struct{ minor int64 }

func (p paymentMethodSubtotal) PreviewCheckoutSubtotal(_ context.Context, c *cart.Cart, _ string) (*shared.Money, error) {
	total := shared.MustNewMoney(p.minor, c.Currency)
	return &total, nil
}

func TestPaymentMethodsAPI(t *testing.T) {
	shippingReg := shipping.NewProviderRegistry()
	if err := shippingReg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	paymentReg := payment.NewProviderRegistry()
	if err := paymentReg.Register(manualpay.NewProvider(), manualpay.Schema()); err != nil {
		t.Fatal(err)
	}
	title, min, countries := "Bank transfer", int64(1000), []string{"PL"}
	rows := availabilitySettings{rows: []method.Settings{
		{Code: "manual", StoreID: "pl", Title: &title, MinOrderTotal: &min, AllowedCountries: &countries, Fields: map[string]any{"instructions": "Use the order number.\r\n\r\nSend the receipt."}},
	}}
	availability := checkoutmethod.NewAvailability(shippingReg, rows, nil).WithPayments(paymentReg)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN", Country: "PL"})
	customerCtx := auth.WithIdentity(ctx, identity.Identity{UserID: "customer", Role: identity.RoleCustomer})
	activeCart, err := cart.NewCart("cart", "PLN")
	if err != nil {
		t.Fatal(err)
	}
	if err := activeCart.SetCustomerID("customer"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, country string
		ctx           context.Context
		cart          *cart.Cart
		amount        int64
		status, count int
	}{
		{"authenticated cart", "pl", customerCtx, &activeCart, 1000, 200, 1},
		{"owned explicit cart", "PL&cart_id=cart", customerCtx, &activeCart, 1000, 200, 1},
		{"unknown explicit cart", "PL&cart_id=missing", customerCtx, &activeCart, 1000, 404, 0},
		{"below minimum", "PL", customerCtx, &activeCart, 999, 200, 0},
		{"without cart", "", customerCtx, nil, 0, 200, 1},
		{"different country", "DE", customerCtx, nil, 0, 200, 0},
		{"invalid country", "POL", customerCtx, nil, 0, 422, 0},
		{"guest", "", ctx, nil, 0, 401, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := RequireAuth()(PaymentMethods(availability, paymentMethodCart{tc.cart}, paymentMethodSubtotal{tc.amount}))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/checkout/payment-methods?country="+tc.country, nil).WithContext(tc.ctx))
			if rec.Code != tc.status {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.status != http.StatusOK {
				return
			}
			var body struct{ Data []paymentMethodResponse }
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Data == nil || len(body.Data) != tc.count {
				t.Fatalf("methods=%+v err=%v body=%s", body.Data, err, rec.Body.String())
			}
			if tc.count == 1 {
				got := body.Data[0]
				if got.Title != title || got.Code != "manual" || len(got.Instructions) != 2 || got.Instructions[1] != "Send the receipt." {
					t.Fatalf("unexpected method: %+v", got)
				}
			}
		})
	}
}

func TestCheckoutPaymentRequiredForShipping(t *testing.T) {
	h := &StorefrontHandler{}
	req := httptest.NewRequest(http.MethodPost, "/checkout/payment", nil)
	for _, tc := range []struct {
		name        string
		ships       bool
		cost        int64
		wantPayment bool
	}{
		{"digital order", false, 0, false},
		{"free shipping", true, 0, false},
		{"paid shipping", true, 500, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := StorefrontCheckoutPageData{NeedsShipping: tc.ships, SelectedRate: &StorefrontCheckoutRate{cost: shared.MustNewMoney(tc.cost, "PLN")}}
			got, err := h.paymentRequiredForShipping(req, nil, &page)
			if err != nil || got != tc.wantPayment {
				t.Fatalf("payment required=%v, want %v, err=%v", got, tc.wantPayment, err)
			}
		})
	}
}
