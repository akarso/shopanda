package storefront_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	cartApp "github.com/akarso/shopanda/internal/application/cart"
	"github.com/akarso/shopanda/internal/application/composition"
	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/application/hooks"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/internal/domain/customer"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/jwt/jwttest"
	"github.com/akarso/shopanda/internal/platform/logger"

	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontHandler_Home_ShowsAccountLoginEntry_WhenAnonymous(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock())
	router := newStorefrontRouter(h)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/account/login") {
		t.Fatalf("expected anonymous account login entry in body: %s", body)
	}
	if strings.Contains(body, "/account/logout") {
		t.Fatalf("did not expect logout control in anonymous body: %s", body)
	}
}

func TestStorefrontHandler_Home_ShowsAccountControls_WhenAuthenticated(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{})
	router := newStorefrontRouter(h)

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	id = id.WithDisplayName("Ada Lovelace")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Ada Lovelace") {
		t.Fatalf("expected signed-in account name in body: %s", body)
	}
	if !strings.Contains(body, "/account/profile") {
		t.Fatalf("expected profile link in body: %s", body)
	}
	if !strings.Contains(body, "/account/orders") {
		t.Fatalf("expected orders link in body: %s", body)
	}
	if !strings.Contains(body, "/account/security") {
		t.Fatalf("expected security link in body: %s", body)
	}
	if !strings.Contains(body, "/account/logout") {
		t.Fatalf("expected logout control in body: %s", body)
	}
}

type storefrontAccountCustomerRepoStub struct {
	customers map[string]*customer.Customer
	byEmail   map[string]*customer.Customer
	bumpErr   error
	changeErr error
}

func newStorefrontAccountCustomerRepoStub() *storefrontAccountCustomerRepoStub {
	return &storefrontAccountCustomerRepoStub{customers: map[string]*customer.Customer{}, byEmail: map[string]*customer.Customer{}}
}

func (r *storefrontAccountCustomerRepoStub) FindByID(_ context.Context, id string) (*customer.Customer, error) {
	return r.customers[id], nil
}

func (r *storefrontAccountCustomerRepoStub) FindByEmail(_ context.Context, email string) (*customer.Customer, error) {
	return r.byEmail[email], nil
}

func (r *storefrontAccountCustomerRepoStub) Create(_ context.Context, c *customer.Customer) error {
	r.customers[c.ID] = c
	r.byEmail[c.Email] = c
	return nil
}

func (r *storefrontAccountCustomerRepoStub) UpdateProfile(_ context.Context, customerID, firstName, lastName string) error {
	c := r.customers[customerID]
	if c == nil {
		return apperror.NotFound("customer not found")
	}
	c.FirstName = firstName
	c.LastName = lastName
	return nil
}

func (r *storefrontAccountCustomerRepoStub) SetPendingEmailNonce(_ context.Context, customerID, nonce string) error {
	c := r.customers[customerID]
	if c == nil {
		return apperror.NotFound("customer not found")
	}
	c.SetPendingEmailNonce(nonce)
	return nil
}

func (r *storefrontAccountCustomerRepoStub) ConfirmEmailChange(_ context.Context, customerID, nonce, newEmail string) error {
	c := r.customers[customerID]
	if c == nil || nonce == "" || c.PendingEmailNonce != nonce {
		return apperror.NotFound("customer not found or email change link no longer valid")
	}
	for email, existing := range r.byEmail {
		if existing.ID == c.ID {
			delete(r.byEmail, email)
		}
	}
	c.ApplyEmailChange(newEmail)
	r.byEmail[c.Email] = c
	return nil
}

func (r *storefrontAccountCustomerRepoStub) MarkEmailVerified(_ context.Context, customerID string) error {
	if c := r.customers[customerID]; c != nil {
		c.MarkEmailVerified()
	}
	return nil
}

func (r *storefrontAccountCustomerRepoStub) ListCustomers(_ context.Context, _, _ int) ([]customer.Customer, error) {
	return nil, nil
}

func (r *storefrontAccountCustomerRepoStub) BumpTokenGeneration(_ context.Context, customerID string) error {
	if r.bumpErr != nil {
		return r.bumpErr
	}
	if c := r.customers[customerID]; c != nil {
		c.BumpTokenGeneration()
	}
	return nil
}

func (r *storefrontAccountCustomerRepoStub) ChangePasswordAndBumpTokenGeneration(_ context.Context, customerID, passwordHash string) error {
	if r.changeErr != nil {
		return r.changeErr
	}
	if c := r.customers[customerID]; c != nil {
		c.PasswordHash = passwordHash
		c.BumpTokenGeneration()
	}
	return nil
}

func (r *storefrontAccountCustomerRepoStub) Delete(_ context.Context, id string) error {
	if c := r.customers[id]; c != nil {
		delete(r.byEmail, c.Email)
	}
	delete(r.customers, id)
	return nil
}

type storefrontAccountResetRepoStub struct{}

func (r *storefrontAccountResetRepoStub) Create(_ context.Context, _ *customer.PasswordResetToken) error {
	return nil
}
func (r *storefrontAccountResetRepoStub) FindByTokenHash(_ context.Context, _ string) (*customer.PasswordResetToken, error) {
	return nil, nil
}
func (r *storefrontAccountResetRepoStub) MarkUsed(_ context.Context, _ string) error { return nil }

type storefrontAccountOrderRepoStub struct {
	byID       map[string]*order.Order
	byCustomer map[string][]order.Order
}

func newStorefrontAccountOrderRepoStub() *storefrontAccountOrderRepoStub {
	return &storefrontAccountOrderRepoStub{byID: map[string]*order.Order{}, byCustomer: map[string][]order.Order{}}
}

func (r *storefrontAccountOrderRepoStub) FindByID(_ context.Context, id string) (*order.Order, error) {
	return r.byID[id], nil
}

func (r *storefrontAccountOrderRepoStub) FindByIDs(ctx context.Context, ids []string) (map[string]*order.Order, error) {
	out := make(map[string]*order.Order, len(ids))
	for _, id := range ids {
		o, err := r.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out[o.ID] = o
		}
	}
	return out, nil
}

func (r *storefrontAccountOrderRepoStub) FindByCustomerID(_ context.Context, customerID string) ([]order.Order, error) {
	return r.byCustomer[customerID], nil
}

func (r *storefrontAccountOrderRepoStub) FindByContactEmail(_ context.Context, _ string) ([]order.Order, error) {
	return nil, nil
}

func (r *storefrontAccountOrderRepoStub) List(_ context.Context, _, _ int) ([]order.Order, error) {
	return nil, nil
}
func (r *storefrontAccountOrderRepoStub) Save(_ context.Context, _ *order.Order) error { return nil }
func (r *storefrontAccountOrderRepoStub) UpdateStatus(_ context.Context, _ *order.Order) error {
	return nil
}
func (r *storefrontAccountOrderRepoStub) LinkToCustomer(_ context.Context, _ *order.Order) error {
	return nil
}
func (r *storefrontAccountOrderRepoStub) LinkToCustomerByContactEmail(_ context.Context, _, _ string, _ time.Time) (int64, error) {
	return 0, nil
}
func (r *storefrontAccountOrderRepoStub) ListPaidTaxSnapshots(context.Context, time.Time, time.Time) ([]order.TaxSnapshotRow, error) {
	return nil, nil
}
func (r *storefrontAccountOrderRepoStub) ListCreatedSince(context.Context, time.Time, string, int) ([]order.Order, error) {
	return nil, nil
}


type storefrontAccountDeleterStub struct{ deleted string }

func (d *storefrontAccountDeleterStub) DeleteAccount(_ context.Context, customerID string) error {
	d.deleted = customerID
	return nil
}

func newStorefrontAuthService(t *testing.T) (*appAuth.Service, *storefrontAccountCustomerRepoStub) {
	t.Helper()
	return newStorefrontAuthServiceWithBus(t, nil)
}

func newStorefrontAuthServiceWithBus(t *testing.T, bus *event.Bus) (*appAuth.Service, *storefrontAccountCustomerRepoStub) {
	t.Helper()
	repo := newStorefrontAccountCustomerRepoStub()
	issuer, err := jwt.NewIssuer(jwttest.TestSecret, time.Hour)
	if err != nil {
		t.Fatalf("NewIssuer: %v", err)
	}
	log := logger.NewWithWriter(io.Discard, "error")
	if bus == nil {
		bus = event.NewBus(log)
	}
	return appAuth.NewService(repo, &storefrontAccountResetRepoStub{}, issuer, bus, log, time.Hour), repo
}

func storefrontMarkCustomerEmailVerified(t *testing.T, repo *storefrontAccountCustomerRepoStub, customerID string) {
	t.Helper()
	c := repo.customers[customerID]
	if c == nil {
		t.Fatalf("customer %q not found", customerID)
	}
	c.MarkEmailVerified()
}

type storefrontAccountEmailTokenClaims struct {
	CustomerID string `json:"customer_id"`
	RedirectTo string `json:"redirect_to"`
	ExpiresAt  int64  `json:"expires_at"`
}

func assertStorefrontEmailVerificationEvent(t *testing.T, published []customer.EmailVerificationRequestedData, wantRedirect string) {
	t.Helper()
	if len(published) == 0 {
		t.Fatal("expected email verification event to be published")
	}
	verifyURL := published[len(published)-1].VerifyURL
	parsed, err := url.Parse(verifyURL)
	if err != nil {
		t.Fatalf("Parse verify URL: %v", err)
	}
	if parsed.Scheme != "https" || parsed.Host != "shop.test" {
		t.Fatalf("verify URL host = %s://%s, want https://shop.test", parsed.Scheme, parsed.Host)
	}
	if parsed.Path != "/account/verify-email" {
		t.Fatalf("verify path = %q, want %q", parsed.Path, "/account/verify-email")
	}
	token := strings.TrimSpace(parsed.Query().Get("email_token"))
	if token == "" {
		t.Fatal("expected email_token in verification URL")
	}
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		t.Fatalf("email token = %q, want payload.signature", token)
	}
	rawClaims, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("Decode token payload: %v", err)
	}
	var claims storefrontAccountEmailTokenClaims
	if err := json.Unmarshal(rawClaims, &claims); err != nil {
		t.Fatalf("Unmarshal token claims: %v", err)
	}
	if claims.RedirectTo != wantRedirect {
		t.Fatalf("token redirect_to = %q, want %q", claims.RedirectTo, wantRedirect)
	}
}

func storefrontAccountCSRFCookie(t *testing.T, handler http.Handler, path string) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", path, nil)
	handler.ServeHTTP(rec, req)
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_csrf" {
			return cookie
		}
	}
	t.Fatalf("missing storefront CSRF cookie for %s", path)
	return nil
}

func storefrontAccountSecurityVerifiedCookie(t *testing.T, handler http.Handler, id identity.Identity, redirectTo string) (*http.Cookie, *http.Cookie) {
	t.Helper()
	csrfCookie := storefrontAccountCSRFCookie(t, handler, "/account/security/verify")
	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {redirectTo},
		"password":    {"password123"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/security/verify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("verify status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != redirectTo {
		t.Fatalf("verify location = %q, want %q", rec.Header().Get("Location"), redirectTo)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_security_verify" {
			return csrfCookie, cookie
		}
	}
	t.Fatal("expected storefront security verification cookie")
	return nil, nil
}

func TestStorefrontHandler_AccountLogin_SetsSessionCookie(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	_, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{})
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
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/orders" {
		t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), "/account/orders")
	}
	var sessionCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_session" {
			sessionCookie = cookie
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("expected storefront session cookie to be set")
	}
}

func TestStorefrontHandler_AccountLogin_ClaimsGuestCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	guestCart, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := cartSvc.AddItem(context.Background(), guestCart.ID, "", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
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

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	activeCart, err := cartSvc.GetActiveCartByCustomer(context.Background(), out.CustomerID)
	if err != nil {
		t.Fatalf("GetActiveCartByCustomer: %v", err)
	}
	if activeCart.ID != guestCart.ID {
		t.Fatalf("active cart id = %q, want %q", activeCart.ID, guestCart.ID)
	}
	if activeCart.TotalQuantity() != 2 {
		t.Fatalf("total quantity = %d, want 2", activeCart.TotalQuantity())
	}
	cleared := false
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" && cookie.MaxAge < 0 && cookie.Expires.Unix() == 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("expected storefront cart cookie to be cleared after login cart claim")
	}
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	cartRec := httptest.NewRecorder()
	cartReq := httptest.NewRequest("GET", "/cart", nil)
	cartReq = cartReq.WithContext(auth.WithIdentity(cartReq.Context(), id))
	router.ServeHTTP(cartRec, cartReq)
	if cartRec.Code != http.StatusOK {
		t.Fatalf("cart status = %d, want %d; body: %s", cartRec.Code, http.StatusOK, cartRec.Body.String())
	}
	if strings.Contains(cartRec.Body.String(), "Your cart is empty.") {
		t.Fatalf("expected claimed cart to render items, got body: %s", cartRec.Body.String())
	}
}

func TestStorefrontHandler_AccountRegister_ClaimsGuestCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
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
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/register")

	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/orders"},
		"first_name":  {"Ada"},
		"last_name":   {"Lovelace"},
		"email":       {"ada@example.com"},
		"password":    {"password123"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/register", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: guestCart.ID})
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	createdCustomer := repo.byEmail["ada@example.com"]
	if createdCustomer == nil {
		t.Fatal("expected registered customer to be persisted")
	}
	activeCart, err := cartSvc.GetActiveCartByCustomer(context.Background(), createdCustomer.ID)
	if err != nil {
		t.Fatalf("GetActiveCartByCustomer: %v", err)
	}
	if activeCart.ID != guestCart.ID {
		t.Fatalf("active cart id = %q, want %q", activeCart.ID, guestCart.ID)
	}
	if activeCart.TotalQuantity() != 1 {
		t.Fatalf("total quantity = %d, want 1", activeCart.TotalQuantity())
	}
	cleared := false
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" && cookie.MaxAge < 0 && cookie.Expires.Unix() == 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("expected storefront cart cookie to be cleared after register cart claim")
	}
}

func TestStorefrontHandler_AccountRegister_SendsEmailVerificationLink(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	bus := event.NewBus(logger.New("error"))
	authSvc, _ := newStorefrontAuthServiceWithBus(t, bus)
	var verifyURL string
	bus.On(customer.EventEmailVerificationRequested, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(customer.EmailVerificationRequestedData)
		if !ok {
			t.Fatalf("event data type = %T", evt.Data)
		}
		verifyURL = data.VerifyURL
		return nil
	})
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).
		WithAccountSecurity("test-secret", 10*time.Minute).
		WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/register")

	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/orders"},
		"first_name":  {"Ada"},
		"last_name":   {"Lovelace"},
		"email":       {"ada@example.com"},
		"password":    {"password123"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/register", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/verify-email?redirect_to=%2Faccount%2Forders&sent=1" {
		t.Fatalf("location = %q", rec.Header().Get("Location"))
	}
	if verifyURL == "" {
		t.Fatal("expected email verification event to publish a verify URL")
	}
	parsed, err := url.Parse(verifyURL)
	if err != nil {
		t.Fatalf("Parse verify URL: %v", err)
	}
	if parsed.Path != "/account/verify-email" {
		t.Fatalf("verify path = %q, want %q", parsed.Path, "/account/verify-email")
	}
	if parsed.Query().Get("email_token") == "" {
		t.Fatal("expected email_token query parameter")
	}
}

func TestStorefrontHandler_AccountVerifyEmail_MarksCustomerVerified(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	bus := event.NewBus(logger.New("error"))
	authSvc, repo := newStorefrontAuthServiceWithBus(t, bus)
	var verifyURL string
	bus.On(customer.EventEmailVerificationRequested, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(customer.EmailVerificationRequestedData)
		if !ok {
			t.Fatalf("event data type = %T", evt.Data)
		}
		verifyURL = data.VerifyURL
		return nil
	})
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).
		WithAccountSecurity("test-secret", 10*time.Minute).
		WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/register")

	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/orders"},
		"first_name":  {"Ada"},
		"last_name":   {"Lovelace"},
		"email":       {"ada@example.com"},
		"password":    {"password123"},
	}
	registerRec := httptest.NewRecorder()
	registerReq := httptest.NewRequest("POST", "/account/register", strings.NewReader(form.Encode()))
	registerReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	registerReq.AddCookie(csrfCookie)
	router.ServeHTTP(registerRec, registerReq)

	if verifyURL == "" {
		t.Fatal("expected email verification event to publish a verify URL")
	}
	verifyRec := httptest.NewRecorder()
	verifyReq := httptest.NewRequest("GET", verifyURL, nil)
	router.ServeHTTP(verifyRec, verifyReq)

	if verifyRec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", verifyRec.Code, http.StatusOK, verifyRec.Body.String())
	}
	registered := repo.byEmail["ada@example.com"]
	if registered == nil || registered.EmailVerifiedAt == nil {
		t.Fatal("expected registered customer email to be marked verified")
	}
	if !strings.Contains(verifyRec.Body.String(), "Your email address is verified.") {
		t.Fatalf("expected verification success in body: %s", verifyRec.Body.String())
	}
}

func TestStorefrontHandler_AccountVerifyEmail_DeletedCustomer_ShowsInvalidLink(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	bus := event.NewBus(logger.New("error"))
	authSvc, repo := newStorefrontAuthServiceWithBus(t, bus)
	var verifyURL string
	bus.On(customer.EventEmailVerificationRequested, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(customer.EmailVerificationRequestedData)
		if !ok {
			t.Fatalf("event data type = %T", evt.Data)
		}
		verifyURL = data.VerifyURL
		return nil
	})
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).
		WithAccountSecurity("test-secret", 10*time.Minute).
		WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/register")

	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/orders"},
		"first_name":  {"Ada"},
		"last_name":   {"Lovelace"},
		"email":       {"ada@example.com"},
		"password":    {"password123"},
	}
	registerRec := httptest.NewRecorder()
	registerReq := httptest.NewRequest("POST", "/account/register", strings.NewReader(form.Encode()))
	registerReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	registerReq.AddCookie(csrfCookie)
	router.ServeHTTP(registerRec, registerReq)

	registered := repo.byEmail["ada@example.com"]
	if registered == nil {
		t.Fatal("expected registered customer to exist")
	}
	delete(repo.customers, registered.ID)
	delete(repo.byEmail, registered.Email)

	verifyRec := httptest.NewRecorder()
	verifyReq := httptest.NewRequest("GET", verifyURL, nil)
	router.ServeHTTP(verifyRec, verifyReq)

	if verifyRec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d; body: %s", verifyRec.Code, http.StatusUnauthorized, verifyRec.Body.String())
	}
	if !strings.Contains(verifyRec.Body.String(), "This email verification link is invalid or has expired.") {
		t.Fatalf("expected invalid link message in body: %s", verifyRec.Body.String())
	}
}

func TestStorefrontHandler_AccountOrderDetail_IncludesLineExtensions(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 2, shared.MustNewMoney(1500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", out.CustomerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	orders.byID[o.ID] = &o
	orders.byCustomer[out.CustomerID] = []order.Order{o}

	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.gift.message",
		Label:       "Gift message",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetOrderItem,
		StorageMode: domainext.StorageSnapshot,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.secret",
		Label:       "Secret",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetOrderItem,
		StorageMode: domainext.StorageSnapshot,
		Visibility:  domainext.VisibilityPrivate,
	}); err != nil {
		t.Fatalf("register private: %v", err)
	}
	extRepo := newOrderTestExtensionValueRepo()
	msg := "Hello Ada"
	secret := "nope"
	extRepo.values[orderTestExtKey(domainext.OrderItemTarget("ord-1", "var-1"), "acme.gift.message")] = domainext.Value{
		FieldCode:  "acme.gift.message",
		TargetType: domainext.TargetOrderItem,
		TargetID:   "ord-1:var-1",
		Payload:    domainext.ValuePayload{StringValue: &msg},
	}
	extRepo.values[orderTestExtKey(domainext.OrderItemTarget("ord-1", "var-1"), "acme.secret")] = domainext.Value{
		FieldCode:  "acme.secret",
		TargetType: domainext.TargetOrderItem,
		TargetID:   "ord-1:var-1",
		Payload:    domainext.ValuePayload{StringValue: &secret},
	}
	values := extensionapp.NewValueService(reg, extRepo)

	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{}).
		WithExtensions(values)

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders/ord-1", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `data-variant="var-1"`) {
		t.Fatalf("body missing VariantID: %s", body)
	}
	if !strings.Contains(body, `data-field="acme.gift.message"`) || !strings.Contains(body, "Gift message:Hello Ada") {
		t.Fatalf("body missing extension: %s", body)
	}
	if strings.Contains(body, "nope") || strings.Contains(body, "acme.secret") {
		t.Fatalf("private extension leaked into account HTML: %s", body)
	}
}

func TestStorefrontHandler_AccountOrderDetail_OrderLineDisplayImage(t *testing.T) {
	extensionapp.SetImageHostLookupForTest(t, func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	})
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", out.CustomerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	orders.byID[o.ID] = &o
	orders.byCustomer[out.CustomerID] = []order.Order{o}

	hookReg := hooks.NewRegistry(nil)
	_ = hookReg.Register(hooks.HookOrderLineDisplay, 100, "metaldogs", func(ctx *hooks.Context) error {
		raw, _ := ctx.Get("fields")
		fields := raw.(*[]extapi.OrderLineDisplayField)
		*fields = append(*fields, extapi.OrderLineDisplayField{
			Code:  "plugin.thumb",
			Label: "Design",
			Kind:  extapi.DisplayKindImage,
			Value: "https://cdn.example/thumb.png",
			Alt:   "order thumbnail",
		})
		return nil
	})

	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{}).
		WithOrderLineHooks(hookReg)

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders/ord-1", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `src="https://cdn.example/thumb.png"`) || !strings.Contains(body, `alt="order thumbnail"`) {
		t.Fatalf("body missing https img: %s", body)
	}
	if !strings.Contains(body, `data-field="plugin.thumb"`) {
		t.Fatalf("body missing field code: %s", body)
	}
}

func TestStorefrontHandler_AccountOrderDetail_OrderLineDisplayLanguageFromQuery(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "lang@example.com", Password: "password123", FirstName: "Lang", LastName: "Test"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-lang", out.CustomerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	o.Language = "de" // page must use request lang, not order lang
	orders.byID[o.ID] = &o

	var sawLang string
	hookReg := hooks.NewRegistry(nil)
	_ = hookReg.Register(hooks.HookOrderLineDisplay, 100, "metaldogs", func(ctx *hooks.Context) error {
		if raw, ok := ctx.Get("language"); ok {
			sawLang, _ = raw.(string)
		}
		return nil
	})

	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{}).
		WithOrderLineHooks(hookReg)

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	st, err := store.NewDefaultStore("s-1", "default", "Default", "EUR", "PL", "en", "")
	if err != nil {
		t.Fatalf("NewDefaultStore: %v", err)
	}
	// ?lang= picks only among the store's languages (PR-2230).
	if err := st.SetExtraLanguages([]string{"pl"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders/ord-lang?lang=pl", nil)
	req = req.WithContext(auth.WithIdentity(store.WithStore(req.Context(), &st), id))
	httpshared.LanguageMiddleware()(newStorefrontRouter(h)).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if sawLang != "pl" {
		t.Fatalf("hook language = %q, want pl from ?lang=", sawLang)
	}
}

func TestStorefrontHandler_AccountOrderDetail_OrderLineDisplayLanguageFromStore(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "storelang@example.com", Password: "password123", FirstName: "Store", LastName: "Lang"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-store-lang", out.CustomerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	o.Language = "de" // page must use store lang when request has no WithLanguage
	orders.byID[o.ID] = &o

	var sawLang string
	hookReg := hooks.NewRegistry(nil)
	_ = hookReg.Register(hooks.HookOrderLineDisplay, 100, "metaldogs", func(ctx *hooks.Context) error {
		if raw, ok := ctx.Get("language"); ok {
			sawLang, _ = raw.(string)
		}
		return nil
	})

	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{}).
		WithOrderLineHooks(hookReg)

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	st, err := store.NewDefaultStore("s-1", "default", "Default", "EUR", "PL", "pl", "")
	if err != nil {
		t.Fatalf("NewDefaultStore: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders/ord-store-lang", nil)
	// No LanguageMiddleware / WithLanguage — storefront falls back to store.Language.
	req = req.WithContext(auth.WithIdentity(store.WithStore(req.Context(), &st), id))
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if sawLang != "pl" {
		t.Fatalf("hook language = %q, want pl from store (not order de)", sawLang)
	}
}

func TestStorefrontHandler_AccountOrderDetail_ExtensionFailureStillRenders(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 2, shared.MustNewMoney(1500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", out.CustomerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	orders.byID[o.ID] = &o
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{}).
		WithExtensions(boomStorefrontExtAPI{reg: extensionapp.NewRegistry()})

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders/ord-1", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 when extensions fail; body: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Widget") || !strings.Contains(body, `data-variant="var-1"`) {
		t.Fatalf("expected core line without extensions: %s", body)
	}
}

type boomStorefrontExtAPI struct {
	reg *extensionapp.Registry
}

func (b boomStorefrontExtAPI) Registry() *extensionapp.Registry { return b.reg }
func (b boomStorefrontExtAPI) List(context.Context, domainext.Target, bool) ([]domainext.Value, error) {
	return nil, nil
}
func (b boomStorefrontExtAPI) ListByOrderItems(context.Context, string, []string, bool) (map[string][]domainext.Value, error) {
	return nil, errors.New("list boom")
}
func (b boomStorefrontExtAPI) UpsertBatch(context.Context, domainext.Target, []domainext.ValueInput, string, bool) ([]domainext.Value, error) {
	return nil, errors.New("unused")
}
func (b boomStorefrontExtAPI) Delete(context.Context, domainext.Target, string, bool) error {
	return errors.New("unused")
}

func TestStorefrontHandler_AccountOrders_RendersCustomerOrders(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	_ = repo
	orders := newStorefrontAccountOrderRepoStub()
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 2, shared.MustNewMoney(1500, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", out.CustomerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	orders.byID[o.ID] = &o
	orders.byCustomer[out.CustomerID] = []order.Order{o}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, orders, &storefrontAccountDeleterStub{})

	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "ord-1") || !strings.Contains(body, "€30.00") {
		t.Fatalf("body missing order data: %s", body)
	}
}

// PR-2203: the order date follows the store's date pattern (UTC day until
// PR-2211); without a store it stays ISO.
func TestStorefrontHandler_AccountOrders_DateByStore(t *testing.T) {
	engine := createTestTheme(t)
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1500, "PLN"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", out.CustomerID, "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	o.CreatedAt = time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)
	orders := newStorefrontAccountOrderRepoStub()
	orders.byID[o.ID] = &o
	orders.byCustomer[out.CustomerID] = []order.Order{o}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{})
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	for _, c := range []struct {
		st   *store.Store
		want string
	}{
		{&store.Store{ID: "pl", Language: "pl", Country: "PL", Currency: "PLN"}, "<span>15.12.2026</span>"},
		{&store.Store{ID: "us", Language: "en", Country: "US", Currency: "PLN"}, "<span>12/15/2026</span>"},
		{nil, "<span>2026-12-15</span>"},
	} {
		req := httptest.NewRequest("GET", "/account/orders", nil)
		ctx := auth.WithIdentity(req.Context(), id)
		if c.st != nil {
			ctx = store.WithStore(ctx, c.st)
		}
		rec := httptest.NewRecorder()
		newStorefrontRouter(h).ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.want) {
			t.Fatalf("store %+v: status %d, want %q in %s", c.st, rec.Code, c.want, rec.Body.String())
		}
	}
}

type storefrontRegionalConfig map[string]interface{}

func (c storefrontRegionalConfig) Get(_ context.Context, key string) (interface{}, error) {
	return c[key], nil
}

// PR-2211: the day is taken in the store time zone, and the format locale
// setting wins over the store language and country.
func TestStorefrontHandler_AccountOrders_DateInStoreTimeZone(t *testing.T) {
	engine := createTestTheme(t)
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1500, "PLN"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", out.CustomerID, "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	// 23:30 UTC on 15 Dec: 00:30 on 16 Dec in Warsaw, 18:30 on 15 Dec in New York.
	o.CreatedAt = time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)
	orders := newStorefrontAccountOrderRepoStub()
	orders.byID[o.ID] = &o
	orders.byCustomer[out.CustomerID] = []order.Order{o}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{})
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	cfg := storefrontRegionalConfig{
		"store::us::locale.time_zone": "America/New_York",
		"store::gb::locale.time_zone": "Europe/London",
		"store::gb::locale.format":    "en-GB",
	}
	regional := httpshared.RegionalMiddleware(cfg, logger.NewWithWriter(io.Discard, "error"))
	for _, c := range []struct {
		st   *store.Store
		want string
	}{
		{&store.Store{ID: "pl", Language: "pl", Country: "PL", Currency: "PLN"}, "<span>16.12.2026</span>"},
		{&store.Store{ID: "us", Language: "en", Country: "US", Currency: "PLN"}, "<span>12/15/2026</span>"},
		{&store.Store{ID: "gb", Language: "en", Country: "US", Currency: "PLN"}, "<span>15/12/2026</span>"},
	} {
		req := httptest.NewRequest("GET", "/account/orders", nil)
		ctx := store.WithStore(auth.WithIdentity(req.Context(), id), c.st)
		rec := httptest.NewRecorder()
		regional(newStorefrontRouter(h)).ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.want) {
			t.Fatalf("store %s: status %d, want %q in %s", c.st.ID, rec.Code, c.want, rec.Body.String())
		}
	}
}

func TestStorefrontHandler_AccountProfile_Update(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{})
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/profile")

	form := url.Values{
		"csrf_token": {csrfCookie.Value},
		"first_name": {"Grace"},
		"last_name":  {"Hopper"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/profile", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/profile?updated=1" {
		t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), "/account/profile?updated=1")
	}
	if repo.customers[out.CustomerID].FirstName != "Grace" || repo.customers[out.CustomerID].LastName != "Hopper" {
		t.Fatalf("profile = %q %q, want Grace Hopper", repo.customers[out.CustomerID].FirstName, repo.customers[out.CustomerID].LastName)
	}
}

func TestStorefrontHandler_AccountProfile_DoesNotRenderSecurityForms(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{})
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/profile", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/account/security") {
		t.Fatalf("expected security navigation link in body: %s", body)
	}
	if strings.Contains(body, "/account/security/password") || strings.Contains(body, "/account/security/delete") {
		t.Fatalf("expected profile page to omit security forms, got body: %s", body)
	}
}

func TestStorefrontHandler_AccountProfile_RemainsAvailableWhenStepUpEnabled(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/profile", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if location := rec.Header().Get("Location"); location != "" {
		t.Fatalf("location = %q, want empty", location)
	}
}

func TestStorefrontHandler_AccountSecurity_RedirectsToVerification_WhenStepUpRequired(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/security", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/security/verify?redirect_to=%2Faccount%2Fsecurity" {
		t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), "/account/security/verify?redirect_to=%2Faccount%2Fsecurity")
	}
}

func TestStorefrontHandler_AccountSecurity_RedirectsToEmailVerification_WhenEmailUnverified(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	bus := event.NewBus(logger.New("error"))
	var published []customer.EmailVerificationRequestedData
	bus.On(customer.EventEmailVerificationRequested, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(customer.EmailVerificationRequestedData)
		if !ok {
			t.Fatalf("event data type = %T", evt.Data)
		}
		published = append(published, data)
		return nil
	})
	authSvc, _ := newStorefrontAuthServiceWithBus(t, bus)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/security", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/verify-email?redirect_to=%2Faccount%2Fsecurity&sent=1" {
		t.Fatalf("location = %q", rec.Header().Get("Location"))
	}
	assertStorefrontEmailVerificationEvent(t, published, "/account/security")
}

func TestStorefrontHandler_AccountSecurity_AllowsFreshSessionWithoutVerificationCookie(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	id = id.WithAuthenticatedAt(time.Now().UTC())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/security", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
}

func TestStorefrontHandler_AccountSecurity_RedirectsWhenSessionIsStale(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	id = id.WithAuthenticatedAt(time.Now().UTC().Add(-10 * time.Minute))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/security", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/security/verify?redirect_to=%2Faccount%2Fsecurity" {
		t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), "/account/security/verify?redirect_to=%2Faccount%2Fsecurity")
	}
}

func TestStorefrontHandler_AccountSecurityVerify_SetsVerificationCookie(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}

	_, verifiedCookie := storefrontAccountSecurityVerifiedCookie(t, router, id, "/account/security")
	if verifiedCookie.Value == "" || verifiedCookie.MaxAge <= 0 {
		t.Fatalf("expected verification cookie to be set, got %+v", verifiedCookie)
	}
}

func TestStorefrontHandler_AccountSecurityVerify_RedirectsToEmailVerification_WhenEmailUnverified(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	bus := event.NewBus(logger.New("error"))
	var published []customer.EmailVerificationRequestedData
	bus.On(customer.EventEmailVerificationRequested, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(customer.EmailVerificationRequestedData)
		if !ok {
			t.Fatalf("event data type = %T", evt.Data)
		}
		published = append(published, data)
		return nil
	})
	authSvc, _ := newStorefrontAuthServiceWithBus(t, bus)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/security/verify?redirect_to=%2Faccount%2Fsecurity", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/verify-email?redirect_to=%2Faccount%2Fsecurity&sent=1" {
		t.Fatalf("location = %q", rec.Header().Get("Location"))
	}
	assertStorefrontEmailVerificationEvent(t, published, "/account/security")
}

func TestStorefrontHandler_AccountSecurityVerify_EmailLinkRequest_RedirectsAndPublishesURL(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	var verifyURL string
	bus.On(customer.EventSecurityVerificationRequested, func(_ context.Context, evt event.Event) error {
		data := evt.Data.(customer.SecurityVerificationRequestedData)
		verifyURL = data.VerifyURL
		return nil
	})
	authSvc, repo := newStorefrontAuthServiceWithBus(t, bus)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/security/verify")

	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/security"},
		"action":      {"email_link"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/security/verify", strings.NewReader(form.Encode()))
	req.Host = "evil.example"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/security/verify?email_sent=1&redirect_to=%2Faccount%2Fsecurity" {
		t.Fatalf("location = %q", rec.Header().Get("Location"))
	}
	if verifyURL == "" {
		t.Fatal("expected verification URL to be published")
	}
	parsed, err := url.Parse(verifyURL)
	if err != nil {
		t.Fatalf("Parse verifyURL: %v", err)
	}
	if parsed.Path != "/account/security/verify" {
		t.Fatalf("verify path = %q, want %q", parsed.Path, "/account/security/verify")
	}
	if parsed.Scheme != "https" || parsed.Host != "shop.test" {
		t.Fatalf("verify URL host = %s://%s, want https://shop.test", parsed.Scheme, parsed.Host)
	}
	if strings.TrimSpace(parsed.Query().Get("email_token")) == "" {
		t.Fatal("expected email_token in verification URL")
	}
}

func TestStorefrontHandler_AccountSecurityVerify_EmailLink_SetsVerificationCookie(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	var verifyURL string
	bus.On(customer.EventSecurityVerificationRequested, func(_ context.Context, evt event.Event) error {
		data := evt.Data.(customer.SecurityVerificationRequestedData)
		verifyURL = data.VerifyURL
		return nil
	})
	authSvc, repo := newStorefrontAuthServiceWithBus(t, bus)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/security/verify")
	requestForm := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/security"},
		"action":      {"email_link"},
	}
	requestRec := httptest.NewRecorder()
	requestReq := httptest.NewRequest("POST", "/account/security/verify", strings.NewReader(requestForm.Encode()))
	requestReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	requestReq.AddCookie(csrfCookie)
	requestReq = requestReq.WithContext(auth.WithIdentity(requestReq.Context(), id))
	router.ServeHTTP(requestRec, requestReq)

	if verifyURL == "" {
		t.Fatal("expected verification URL to be published")
	}
	parsed, err := url.Parse(verifyURL)
	if err != nil {
		t.Fatalf("Parse verifyURL: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", parsed.RequestURI(), nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/security" {
		t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), "/account/security")
	}
	var verifiedCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_security_verify" {
			verifiedCookie = cookie
			break
		}
	}
	if verifiedCookie == nil || verifiedCookie.Value == "" {
		t.Fatal("expected storefront security verification cookie from email link")
	}
}

func TestStorefrontHandler_AccountSecurityVerify_EmailLinkRequest_ThrottlesRepeatedSends(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	publishCount := 0
	bus.On(customer.EventSecurityVerificationRequested, func(_ context.Context, evt event.Event) error {
		publishCount++
		return nil
	})
	authSvc, repo := newStorefrontAuthServiceWithBus(t, bus)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/security/verify")
	form := url.Values{
		"csrf_token":  {csrfCookie.Value},
		"redirect_to": {"/account/security"},
		"action":      {"email_link"},
	}

	firstRec := httptest.NewRecorder()
	firstReq := httptest.NewRequest("POST", "/account/security/verify", strings.NewReader(form.Encode()))
	firstReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	firstReq.AddCookie(csrfCookie)
	firstReq = firstReq.WithContext(auth.WithIdentity(firstReq.Context(), id))
	router.ServeHTTP(firstRec, firstReq)

	if firstRec.Code != http.StatusSeeOther {
		t.Fatalf("first status = %d, want %d; body: %s", firstRec.Code, http.StatusSeeOther, firstRec.Body.String())
	}

	secondRec := httptest.NewRecorder()
	secondReq := httptest.NewRequest("POST", "/account/security/verify", strings.NewReader(form.Encode()))
	secondReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	secondReq.AddCookie(csrfCookie)
	secondReq = secondReq.WithContext(auth.WithIdentity(secondReq.Context(), id))
	router.ServeHTTP(secondRec, secondReq)

	if secondRec.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want %d; body: %s", secondRec.Code, http.StatusTooManyRequests, secondRec.Body.String())
	}
	body := secondRec.Body.String()
	if !strings.Contains(body, "Please wait before requesting another verification email.") {
		t.Fatalf("expected throttle message in body: %s", body)
	}
	if publishCount != 1 {
		t.Fatalf("publishCount = %d, want 1", publishCount)
	}
}

func TestStorefrontHandler_AccountSecurity_RendersSensitiveActions(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie, verifiedCookie := storefrontAccountSecurityVerifiedCookie(t, router, id, "/account/security")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/security", nil)
	req.AddCookie(csrfCookie)
	req.AddCookie(verifiedCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/account/security/password") {
		t.Fatalf("expected password form action in body: %s", body)
	}
	if !strings.Contains(body, "/account/security/delete") {
		t.Fatalf("expected delete form action in body: %s", body)
	}
	if !strings.Contains(body, "/account/logout") {
		t.Fatalf("expected logout form action in body: %s", body)
	}
}

func TestStorefrontHandler_AccountPassword_RedirectsToEmailVerification_WhenEmailUnverified(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/security/verify")

	form := url.Values{
		"csrf_token":       {csrfCookie.Value},
		"current_password": {"password123"},
		"new_password":     {"newpassword123"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/security/password", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/account/verify-email?redirect_to=%2Faccount%2Fsecurity&sent=1" {
		t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), "/account/verify-email?redirect_to=%2Faccount%2Fsecurity&sent=1")
	}
}

func TestStorefrontHandler_AccountDelete_RequiresConfirmation(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	deleter := &storefrontAccountDeleterStub{}
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), deleter).WithAccountSecurity("test-secret", time.Minute).WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute)
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie, verifiedCookie := storefrontAccountSecurityVerifiedCookie(t, router, id, "/account/security")

	form := url.Values{
		"csrf_token": {csrfCookie.Value},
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
	if deleter.deleted != "" {
		t.Fatalf("deleted = %q, want empty", deleter.deleted)
	}
}

func TestStorefrontHandler_AccountLogout_LogoutFailureDoesNotClearCookie(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	repo.bumpErr = errors.New("invalidate failed")
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{})
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie := storefrontAccountCSRFCookie(t, router, "/account/security")

	form := url.Values{"csrf_token": {csrfCookie.Value}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/logout", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	if location := rec.Header().Get("Location"); location != "" {
		t.Fatalf("location = %q, want empty", location)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_session" && cookie.MaxAge < 0 {
			t.Fatalf("unexpected cleared storefront session cookie on logout failure")
		}
	}
}
