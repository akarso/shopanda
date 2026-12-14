package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	cartApp "github.com/akarso/shopanda/internal/application/cart"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// alwaysMFA asks for an MFA code on every login (enrolled admin).
type alwaysMFA struct{}

func (alwaysMFA) RequiredForLogin(context.Context, *customer.Customer) (bool, error) {
	return true, nil
}
func (alwaysMFA) IssuePendingLogin(*customer.Customer) (string, time.Time, error) {
	return "pending", time.Now().Add(5 * time.Minute), nil
}
func (alwaysMFA) CompleteLogin(context.Context, string, string) (*customer.Customer, error) {
	return nil, nil
}

// PR-1931 review: the storefront sign-in page cannot complete an MFA login.
// It must not set an empty session or move the guest cart; it says where to
// sign in instead.
func TestStorefrontHandler_AccountLogin_MFARequired_NoSessionNoCartClaim(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	authSvc.SetMFAClient(alwaysMFA{})

	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	guestCart, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := cartSvc.AddItem(context.Background(), guestCart.ID, "", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithCart(nil, cartSvc).
		WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{})
	router := newStorefrontRouter(h)
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/login")

	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/orders"},
		"email":       {"ada@example.com"},
		"password":    {"password123"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: guestCart.ID})
	router.ServeHTTP(rec, req)

	if rec.Code == http.StatusSeeOther {
		t.Fatalf("status = 303 to %q, want the login page with a message", rec.Header().Get("Location"))
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_session" {
			t.Fatalf("session cookie set (%q), want none", cookie.Value)
		}
	}
	if !strings.Contains(rec.Body.String(), "admin panel") {
		t.Fatalf("body does not point to the admin panel: %s", rec.Body.String())
	}
	if active, err := cartSvc.GetActiveCartByCustomer(context.Background(), out.CustomerID); err == nil && active != nil {
		t.Fatalf("guest cart moved to the account (%q), want it left alone", active.ID)
	}
}
