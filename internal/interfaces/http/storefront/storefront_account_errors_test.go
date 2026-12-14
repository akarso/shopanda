package storefront_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/logger"

	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// postStorefrontPasswordChange signs in a verified customer and posts the
// password form. It returns the response and what the handler logged.
func postStorefrontPasswordChange(t *testing.T, changeErr error, newPassword string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	return postStorefrontPasswordChangeWithTheme(t, createTestTheme(t), changeErr, newPassword)
}

func postStorefrontPasswordChangeWithTheme(t *testing.T, engine *theme.Engine, changeErr error, newPassword string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, repo := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	storefrontMarkCustomerEmailVerified(t, repo, out.CustomerID)
	repo.changeErr = changeErr
	var logs bytes.Buffer
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, newStorefrontAccountOrderRepoStub(), &storefrontAccountDeleterStub{}).
		WithAccountSecurity("test-secret", time.Minute).
		WithAccountSecurityEmailLinks("https://shop.test", 45*time.Minute).
		WithLog(logger.NewWithWriter(&logs, "debug"))
	router := newStorefrontRouter(h)
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	csrfCookie, verifiedCookie := storefrontAccountSecurityVerifiedCookie(t, router, id, "/account/security")

	form := url.Values{
		"csrf_token":       {csrfCookie.Value},
		"current_password": {"password123"},
		"new_password":     {newPassword},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/account/security/password", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie)
	req.AddCookie(verifiedCookie)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	router.ServeHTTP(rec, req)
	return rec, logs.String()
}

func TestStorefrontHandler_AccountPassword_ValidationError_ShowsMessageWithoutCode(t *testing.T) {
	rec, _ := postStorefrontPasswordChange(t, nil, "short")

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<p>Password must be at least 8 characters.</p>") {
		t.Fatalf("expected plain validation message in body: %s", body)
	}
	if strings.Contains(body, "validation:") {
		t.Fatalf("body shows the error code prefix: %s", body)
	}
}

func TestStorefrontHandler_AccountPassword_UnexpectedError_ShowsGenericTextAndLogs(t *testing.T) {
	rec, logs := postStorefrontPasswordChange(t, errors.New("db: connection refused"), "newpassword123")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Sorry, something went wrong. Please try again later.") {
		t.Fatalf("expected generic error text in body: %s", body)
	}
	if strings.Contains(body, "connection refused") || strings.Contains(body, "auth service") {
		t.Fatalf("body leaks the internal error: %s", body)
	}
	if !strings.Contains(logs, "connection refused") {
		t.Fatalf("expected the real error in the log, got: %s", logs)
	}
}

// PR-2121: theme.yaml storefront.messages gives the shop's wording for a
// server message (and for the generic text); the key ignores case,
// surrounding spaces and a final full stop.
func TestStorefrontHandler_AccountPassword_ThemeMessages(t *testing.T) {
	engine := createTestThemeWithStorefrontYAML(t, `  messages:
    "Password must be at least 8 characters.": "Hasło musi mieć co najmniej 8 znaków."
    "sorry, something went wrong. please try again later": "Coś poszło nie tak. Spróbuj ponownie później."
`)
	rec, _ := postStorefrontPasswordChangeWithTheme(t, engine, nil, "short")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "<p>Hasło musi mieć co najmniej 8 znaków.</p>") {
		t.Fatalf("expected the theme wording: %s", rec.Body.String())
	}

	rec, _ = postStorefrontPasswordChangeWithTheme(t, engine, errors.New("db: connection refused"), "newpassword123")
	if !strings.Contains(rec.Body.String(), "Coś poszło nie tak. Spróbuj ponownie później.") {
		t.Fatalf("expected the theme wording for the generic text: %s", rec.Body.String())
	}
}
