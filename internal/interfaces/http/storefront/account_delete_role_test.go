package storefront_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/account"
	appAuth "github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/legal"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

func newAccountServiceForTest(customers customer.CustomerRepository, consents legal.ConsentRepository) *account.Service {
	log := logger.NewWithWriter(io.Discard, "error")
	return account.NewService(customers, consents, event.NewBus(log), log, nil)
}

// accountSetupWithService wires the JSON account handler to the real account
// service (instead of the stub deleter) so the role rule is exercised.
func accountSetupWithService() (*stubCustomerRepo, *http.ServeMux) {
	cr := newStubCustomerRepo()
	lr := newStubConsentRepo()
	h := storefront.NewAccountHandler(cr, newStubOrderRepo(), lr, newAccountServiceForTest(cr, lr))
	mux := http.NewServeMux()
	mux.Handle("DELETE /api/v1/account", storefront.RequireAuth()(h.Delete()))
	return cr, mux
}

func TestAccountHandler_Delete_AdminRoleRefused(t *testing.T) {
	cr, mux := accountSetupWithService()
	seedCustomer(t, cr, "staff-1")
	cr.customers["staff-1"].Role = customer.RoleManager

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", "/api/v1/account", nil)
	req = testhelper.CustomerRequest(req, "staff-1")
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Admin users") {
		t.Errorf("body = %s, want hint to use Admin users", rec.Body.String())
	}
	if _, ok := cr.customers["staff-1"]; !ok {
		t.Fatal("admin-role account was deleted")
	}
}

func TestAccountHandler_Delete_CustomerRoleDeletedViaService(t *testing.T) {
	cr, mux := accountSetupWithService()
	seedCustomer(t, cr, "cust-1")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", "/api/v1/account", nil)
	req = testhelper.CustomerRequest(req, "cust-1")
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if _, ok := cr.customers["cust-1"]; ok {
		t.Fatal("customer should have been deleted")
	}
}

func TestStorefrontHandler_AccountDelete_AdminRoleRefused(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "staff@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	repo.customers[out.CustomerID].Role = customer.RoleAdmin
	deleter := newAccountServiceForTest(repo, newStubConsentRepo())
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), deleter).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleAdmin)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie, verifiedCookie := storefrontAccountSecurityVerifiedCookie(t, router, id, "/account/security")

	form := url.Values{
		"csrf_token":     {csrfCookie.Value},
		"confirm_delete": {"DELETE"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/security/delete", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req.AddCookie(verifiedCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Admin users") {
		t.Errorf("body does not explain the refusal: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "validation:") {
		t.Errorf("body leaks the error code prefix: %s", rec.Body.String())
	}
	if _, ok := repo.customers[out.CustomerID]; !ok {
		t.Fatal("admin-role account was deleted")
	}
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			t.Errorf("cookie %q cleared on refused delete", c.Name)
		}
	}
}
