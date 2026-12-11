package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/identity"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
)

type guestOrderAttacherStub struct {
	count       int
	linked      int64
	err         error
	attachedFor string
}

func (s *guestOrderAttacherStub) CountGuestOrders(_ context.Context, _ string) (int, error) {
	return s.count, nil
}

func (s *guestOrderAttacherStub) AttachGuestOrders(_ context.Context, customerID string) (int64, error) {
	s.attachedFor = customerID
	if s.err != nil {
		return 0, s.err
	}
	return s.linked, nil
}

func newAttachGuestFixture(t *testing.T, stub *guestOrderAttacherStub) (http.Handler, identity.Identity) {
	t.Helper()
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).
		WithGuestOrderAttacher(stub)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	return newStorefrontRouter(h), id
}

func TestStorefrontHandler_AccountOrders_ShowsGuestOrderNotice(t *testing.T) {
	router, id := newAttachGuestFixture(t, &guestOrderAttacherStub{count: 2})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "2 guest orders") || !strings.Contains(body, `action="/account/orders/attach-guest"`) {
		t.Fatalf("missing guest order notice: %s", body)
	}
}

func TestStorefrontHandler_AccountOrders_NoNoticeWithoutGuestOrders(t *testing.T) {
	router, id := newAttachGuestFixture(t, &guestOrderAttacherStub{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "attach-guest") {
		t.Fatalf("notice shown with no guest orders: %s", rec.Body.String())
	}
}

func postAttachGuest(t *testing.T, router http.Handler, id identity.Identity, withCSRF bool) *httptest.ResponseRecorder {
	t.Helper()
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/login")
	form := url.Values{}
	if withCSRF {
		form.Set("csrf_token", csrfCookie.Value)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/orders/attach-guest", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)
	return rec
}

func TestStorefrontHandler_AccountOrdersAttachGuest_LinksAndRedirects(t *testing.T) {
	stub := &guestOrderAttacherStub{count: 2, linked: 2}
	router, id := newAttachGuestFixture(t, stub)
	rec := postAttachGuest(t, router, id, true)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/account/orders?guest_attached=2" {
		t.Fatalf("Location = %q", got)
	}
	if stub.attachedFor != id.UserID {
		t.Fatalf("attached for %q, want %q", stub.attachedFor, id.UserID)
	}

	// The result page names the outcome.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders?guest_attached=2", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "2 guest orders were added to your account.") {
		t.Fatalf("missing success message: %s", rec.Body.String())
	}
}

func TestStorefrontHandler_AccountOrdersAttachGuest_RequiresCSRF(t *testing.T) {
	stub := &guestOrderAttacherStub{count: 1, linked: 1}
	router, id := newAttachGuestFixture(t, stub)
	rec := postAttachGuest(t, router, id, false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if stub.attachedFor != "" {
		t.Fatal("attach ran without CSRF token")
	}
}

func TestStorefrontHandler_AccountOrdersAttachGuest_UnverifiedShowsError(t *testing.T) {
	stub := &guestOrderAttacherStub{err: apperror.Forbidden("verify your email address before attaching guest orders")}
	router, id := newAttachGuestFixture(t, stub)
	rec := postAttachGuest(t, router, id, true)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/account/orders?guest_attach=failed" {
		t.Fatalf("Location = %q", got)
	}
}
