package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	"github.com/akarso/shopanda/internal/application/composition"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1903: after checkout the cart is checked_out; the storefront must start
// a new empty cart instead of reusing it.

func closeStorefrontCart(t *testing.T, carts *storefrontCartRepoStub, cartID string) {
	t.Helper()
	stored, ok := carts.carts[cartID]
	if !ok {
		t.Fatalf("cart %s not stored", cartID)
	}
	if _, err := carts.CloseForCheckout(context.Background(), cartID, stored.Version); err != nil {
		t.Fatalf("CloseForCheckout: %v", err)
	}
}

func TestStorefrontHandler_AfterCheckout_GuestCookieGetsNewCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)
	router := newStorefrontRouter(h)

	closed, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := cartSvc.AddItem(context.Background(), closed.ID, "", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	closeStorefrontCart(t, carts, closed.ID)
	oldCookie := &http.Cookie{Name: "shopanda_storefront_cart", Value: closed.ID}

	// SSR: the header count does not show the ordered lines.
	countRec := httptest.NewRecorder()
	countReq := httptest.NewRequest(http.MethodGet, "/fragments/cart-count", nil)
	countReq.AddCookie(oldCookie)
	router.ServeHTTP(countRec, countReq)
	if got := strings.TrimSpace(countRec.Body.String()); got != "Cart (0)" {
		t.Fatalf("cart count = %q, want Cart (0)", got)
	}

	// JSON add: a new cart and cookie, the closed cart is untouched.
	token, cookies := storefrontCSRFToken(t, h)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/storefront/cart/items", strings.NewReader(`{"variant_id":"var-1","quantity":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpshared.CSRFHeaderName, token)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	req.AddCookie(oldCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("add status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"total_quantity":1`) {
		t.Fatalf("add body = %s, want only the new line", rec.Body.String())
	}
	var newCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "shopanda_storefront_cart" {
			newCookie = c
		}
	}
	if newCookie == nil || newCookie.Value == closed.ID {
		t.Fatalf("cart cookie = %+v, want a new cart id", newCookie)
	}
	if fresh := carts.carts[newCookie.Value]; fresh == nil || !fresh.IsActive() || fresh.TotalQuantity() != 1 {
		t.Fatalf("new cart = %+v, want active with 1 unit", fresh)
	}
	if old := carts.carts[closed.ID]; old.IsActive() || old.TotalQuantity() != 2 {
		t.Fatalf("closed cart changed: active=%v qty=%d", old.IsActive(), old.TotalQuantity())
	}
}

func TestStorefrontHandler_AfterCheckout_CustomerGetsNewCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)
	router := newStorefrontRouter(h)

	closed, err := cartSvc.CreateCart(context.Background(), "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := cartSvc.AddItem(context.Background(), closed.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	closeStorefrontCart(t, carts, closed.ID)

	countRec := httptest.NewRecorder()
	router.ServeHTTP(countRec, storefrontCustomerRequest(httptest.NewRequest(http.MethodGet, "/fragments/cart-count", nil), "cust-1"))
	if got := strings.TrimSpace(countRec.Body.String()); got != "Cart (0)" {
		t.Fatalf("cart count = %q, want Cart (0)", got)
	}

	token, cookies := storefrontCSRFToken(t, h)
	req := httptest.NewRequest(http.MethodPost, "/storefront/cart/items", strings.NewReader(`{"variant_id":"var-1","quantity":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpshared.CSRFHeaderName, token)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, storefrontCustomerRequest(req, "cust-1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("add status = %d body=%s", rec.Code, rec.Body.String())
	}
	active, err := cartSvc.GetActiveCartByCustomer(context.Background(), "cust-1")
	if err != nil {
		t.Fatalf("GetActiveCartByCustomer: %v", err)
	}
	if active.ID == closed.ID || active.TotalQuantity() != 1 {
		t.Fatalf("active cart = %s qty %d, want a new cart with 1 unit", active.ID, active.TotalQuantity())
	}
}
