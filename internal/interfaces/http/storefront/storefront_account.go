package storefront

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/pkg/storefrontsession"
)

const (
	storefrontSessionCookieMaxAge = 60 * 60 * 24 * 14
)

type StorefrontAccountLoginPageData struct {
	Layout         StorefrontLayoutData
	Theme          theme.Theme
	CSRFToken      string
	RedirectTo     string
	Email          string
	ErrorMessage   string
	SuccessMessage string
}

type StorefrontAccountRegisterPageData struct {
	Layout         StorefrontLayoutData
	Theme          theme.Theme
	CSRFToken      string
	RedirectTo     string
	FirstName      string
	LastName       string
	Email          string
	ErrorMessage   string
	SuccessMessage string
}

type StorefrontAccountEmailVerificationPageData struct {
	Layout         StorefrontLayoutData
	Theme          theme.Theme
	ContinueURL    string
	SuccessMessage string
	ErrorMessage   string
}

type StorefrontAccountOrderRow struct {
	ID        string
	DateText  string
	TotalText string
	Status    string
	URL       string
}

type StorefrontAccountOrdersPageData struct {
	Layout       StorefrontLayoutData
	Theme        theme.Theme
	AccountNav   StorefrontAccountNavData
	Orders       []StorefrontAccountOrderRow
	EmptyMessage string
	ClaimNotice  string
	// GuestOrderCount is the number of unclaimed guest orders under the
	// customer's verified email; above 0 the page offers to attach them.
	GuestOrderCount int
	CSRFToken       string
	SuccessMessage  string
	ErrorMessage    string
}

type StorefrontAccountOrderItem struct {
	// ProductName is filled only on checkout confirmation, from the live
	// catalog. Account and returns leave it empty and render Name. A catalog
	// rename can make this title differ from the snapshotted line.
	ProductName   string
	Name          string
	SKU           string
	VariantID     string
	Quantity      int
	UnitPriceText string
	// DiscountText is the line discount; empty when the line has none.
	DiscountText string
	// LineTotalText is the line net (after its discount).
	LineTotalText string
	// Extensions is the shopper-facing display list (stored public rows plus
	// order.line.display enrich), not the email code→value override map.
	Extensions []StorefrontOrderLineExtensionDisplay
}

// StorefrontOrderLineExtensionDisplay is one display field on account order
// detail and checkout confirmation line rows (Kind text|image).
type StorefrontOrderLineExtensionDisplay struct {
	FieldCode string
	Label     string
	Kind      string
	Value     string
	Alt       string
}

type StorefrontAccountReturnableLine struct {
	VariantID  string
	SKU        string
	Name       string
	Returnable int
}

type StorefrontAccountOrderReturnRow struct {
	ID       string
	Status   string
	Reason   string
	DateText string
	URL      string
}

type StorefrontAccountOrderDetailPageData struct {
	Layout           StorefrontLayoutData
	Theme            theme.Theme
	AccountNav       StorefrontAccountNavData
	CSRFToken        string
	OrderID          string
	DateText         string
	Status           string
	TotalText        string // goods net + shipping + tax (the invoice total)
	SubtotalText     string // goods total before discounts
	DiscountText     string // empty when the order has no discount
	ShippingText     string // empty when the order charged no shipping
	FeesText         string // empty when the order charged no fees (PR-1927)
	TaxText          string // includes the shipping VAT
	Items            []StorefrontAccountOrderItem
	Returns          []StorefrontAccountOrderReturnRow
	ReturnableLines  []StorefrontAccountReturnableLine
	CanRequestReturn bool
	ErrorMessage     string
	SuccessMessage   string
	BackURL          string
	ReturnsURL       string
}

type StorefrontAccountNavData struct {
	OrdersURL      string
	ReturnsURL     string
	ProfileURL     string
	AddressesURL   string
	PreferencesURL string
	SecurityURL    string
	Current        string
}

type StorefrontAccountProfilePageData struct {
	Layout              StorefrontLayoutData
	Theme               theme.Theme
	AccountNav          StorefrontAccountNavData
	CSRFToken           string
	Email               string
	FirstName           string
	LastName            string
	ProfileErrorMessage string
	SuccessMessage      string
}

type StorefrontAccountSecurityPageData struct {
	Layout               StorefrontLayoutData
	Theme                theme.Theme
	AccountNav           StorefrontAccountNavData
	CSRFToken            string
	Email                string
	PasswordErrorMessage string
	DeleteErrorMessage   string
	EmailErrorMessage    string
	EmailChangeMessage   string
}

func (h *StorefrontHandler) Login() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil || !h.hasTemplate(r.Context(), "account_login") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		if storefrontCustomerID(r) != "" {
			http.Redirect(w, r, "/account/orders", http.StatusSeeOther)
			return
		}

		page := StorefrontAccountLoginPageData{
			Layout:     h.layoutDataBestEffort(w, r),
			Theme:      h.themeMeta(r.Context()),
			CSRFToken:  httpshared.CSRFToken(r),
			RedirectTo: "/account/orders",
		}
		if r.Method == http.MethodGet {
			page.RedirectTo = storefrontSafeRedirectPath(r.URL.Query().Get("redirect_to"), "/account/orders")
			if r.URL.Query().Get("password_changed") == "1" {
				page.SuccessMessage = "Password changed. Sign in again to continue."
			}
			if r.URL.Query().Get("logged_out") == "1" {
				page.SuccessMessage = "You have been signed out."
			}
			h.renderPage(w, r, "account_login", page)
			return
		}

		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		page.RedirectTo = storefrontSafeRedirectPath(r.FormValue("redirect_to"), "/account/orders")
		page.Email = strings.TrimSpace(r.FormValue("email"))
		out, err := h.auth.Login(r.Context(), appAuth.LoginInput{
			Email:    page.Email,
			Password: r.FormValue("password"),
			ClientIP: httpshared.ClientIP(r, h.trustedProxies),
		})
		if err != nil {
			page.ErrorMessage = h.accountErrorMessage(r, err)
			h.renderPageStatus(w, r, "account_login", page, storefrontAccountErrorStatus(err))
			return
		}
		if out.MFARequired {
			// This page has no MFA code step (PR-1931): no session, and the
			// guest cart stays a guest cart.
			page.ErrorMessage = h.shopMessage(r.Context(), "This account uses two-step sign-in. Sign in through the admin panel.")
			h.renderPageStatus(w, r, "account_login", page, http.StatusForbidden)
			return
		}
		if err := h.syncStorefrontGuestCart(w, r, out.CustomerID); err != nil {
			h.logStorefrontAccountCartSyncFailure("storefront.account.login.cart_sync_failed", err, r)
		}
		storefrontSetSessionCookie(w, r, out.Token, out.ExpiresAt)
		http.Redirect(w, r, page.RedirectTo, http.StatusSeeOther)
	}
}

func (h *StorefrontHandler) Register() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil || !h.hasTemplate(r.Context(), "account_register") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		if storefrontCustomerID(r) != "" {
			http.Redirect(w, r, "/account/orders", http.StatusSeeOther)
			return
		}

		page := StorefrontAccountRegisterPageData{
			Layout:     h.layoutDataBestEffort(w, r),
			Theme:      h.themeMeta(r.Context()),
			CSRFToken:  httpshared.CSRFToken(r),
			RedirectTo: "/account/orders",
		}
		if r.Method == http.MethodGet {
			page.RedirectTo = storefrontSafeRedirectPath(r.URL.Query().Get("redirect_to"), "/account/orders")
			if r.URL.Query().Get("account_deleted") == "1" {
				page.SuccessMessage = "Account deleted. You can create a new one any time."
			}
			h.renderPage(w, r, "account_register", page)
			return
		}

		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		page.RedirectTo = storefrontSafeRedirectPath(r.FormValue("redirect_to"), "/account/orders")
		page.FirstName = strings.TrimSpace(r.FormValue("first_name"))
		page.LastName = strings.TrimSpace(r.FormValue("last_name"))
		page.Email = strings.TrimSpace(r.FormValue("email"))
		out, err := h.auth.Register(r.Context(), appAuth.RegisterInput{
			Email:     page.Email,
			Password:  r.FormValue("password"),
			FirstName: page.FirstName,
			LastName:  page.LastName,
		})
		if err != nil {
			page.ErrorMessage = h.accountErrorMessage(r, err)
			h.renderPageStatus(w, r, "account_register", page, storefrontAccountErrorStatus(err))
			return
		}
		if err := h.syncStorefrontGuestCart(w, r, out.CustomerID); err != nil {
			h.logStorefrontAccountCartSyncFailure("storefront.account.register.cart_sync_failed", err, r)
		}
		storefrontSetSessionCookie(w, r, out.Token, out.ExpiresAt)
		target := page.RedirectTo
		if redirectToVerification := h.sendStorefrontRegistrationVerification(r, out.CustomerID, page.RedirectTo); redirectToVerification != "" {
			target = redirectToVerification
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

func (h *StorefrontHandler) sendStorefrontRegistrationVerification(r *http.Request, customerID, redirectTo string) string {
	if h.auth == nil || h.security == nil || strings.TrimSpace(h.security.storeBaseURL) == "" {
		return ""
	}
	now := time.Now().UTC()
	token, err := h.security.emailVerificationToken(customerID, redirectTo, now)
	if err != nil {
		h.log.Error("storefront.account.register.email_verification_token_failed", err, map[string]interface{}{
			"customer_id": customerID,
			"path":        r.URL.Path,
		})
		return ""
	}
	verifyURL, err := storefrontAbsoluteURL(h.security.storeBaseURL, "/account/verify-email", url.Values{"email_token": {token}})
	if err != nil {
		h.log.Error("storefront.account.register.email_verification_url_failed", err, map[string]interface{}{
			"customer_id": customerID,
			"path":        r.URL.Path,
		})
		return ""
	}
	if err := h.auth.RequestEmailVerificationLink(r.Context(), customerID, verifyURL); err != nil {
		h.log.Error("storefront.account.register.email_verification_request_failed", err, map[string]interface{}{
			"customer_id": customerID,
			"path":        r.URL.Path,
		})
		return ""
	}
	query := url.Values{}
	query.Set("sent", "1")
	query.Set("redirect_to", storefrontSafeRedirectPath(redirectTo, "/account/orders"))
	return "/account/verify-email?" + query.Encode()
}

func (h *StorefrontHandler) requireStorefrontVerifiedEmail(w http.ResponseWriter, r *http.Request, customerID, redirectTo string) bool {
	if h.auth == nil || h.security == nil || strings.TrimSpace(h.security.storeBaseURL) == "" {
		h.log.Warn("storefront.account.email_verification_unavailable", map[string]interface{}{
			"customer_id":               customerID,
			"path":                      r.URL.Path,
			"has_auth":                  h.auth != nil,
			"has_security":              h.security != nil,
			"store_base_url_configured": h.security != nil && strings.TrimSpace(h.security.storeBaseURL) != "",
		})
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return false
	}
	profile, err := h.auth.Me(r.Context(), customerID)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return false
	}
	if profile.EmailVerifiedAt != nil {
		return true
	}
	redirectTarget := storefrontSafeRedirectPath(redirectTo, storefrontEmailVerificationDefaultRedirect)
	if verificationRedirect := h.sendStorefrontRegistrationVerification(r, customerID, redirectTarget); verificationRedirect != "" {
		http.Redirect(w, r, verificationRedirect, http.StatusSeeOther)
		return false
	}
	query := url.Values{}
	query.Set("sent", "1")
	query.Set("redirect_to", redirectTarget)
	http.Redirect(w, r, "/account/verify-email?"+query.Encode(), http.StatusSeeOther)
	return false
}

func (h *StorefrontHandler) syncStorefrontGuestCart(w http.ResponseWriter, r *http.Request, customerID string) error {
	if h.carts == nil {
		return nil
	}
	cartID, ok := storefrontsession.CartIDFromRequest(r)
	if !ok {
		return nil
	}
	claimed, err := h.carts.ClaimGuestCartResult(r.Context(), strings.TrimSpace(cartID), customerID)
	if err != nil {
		return err
	}
	if claimed != nil {
		h.setClaimDroppedCookie(w, r, claimed.DroppedNames)
	}
	// Clear stale or foreign cart cookies even when ClaimGuestCart becomes a no-op.
	h.storefrontClearCartCookie(w, r)
	return nil
}

func (h *StorefrontHandler) logStorefrontAccountCartSyncFailure(event string, err error, r *http.Request) {
	h.log.Error(event, err, map[string]interface{}{
		"path": r.URL.Path,
	})
	h.log.Info(event+".count", map[string]interface{}{
		"value": 1,
	})
}

func (h *StorefrontHandler) Logout() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		if customerID := storefrontCustomerID(r); customerID != "" {
			if err := h.auth.Logout(r.Context(), customerID); err != nil {
				h.log.Error("storefront.account.logout_failed", err, map[string]interface{}{
					"customer_id": customerID,
					"path":        r.URL.Path,
				})
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}
		storefrontClearSecurityVerifyCookie(w, r)
		storefrontClearSessionCookie(w, r)
		http.Redirect(w, r, "/account/login?logged_out=1", http.StatusSeeOther)
	}
}

func (h *StorefrontHandler) AccountOrders() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.orders == nil || !h.hasTemplate(r.Context(), "account_orders") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		orders, err := h.orders.FindByCustomerID(r.Context(), customerID)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		rows := make([]StorefrontAccountOrderRow, 0, len(orders))
		money := storefrontLocale(r.Context())
		for i := range orders {
			rows = append(rows, storefrontAccountOrderRow(money, &orders[i]))
		}
		layout := h.layoutDataBestEffort(w, r)
		page := StorefrontAccountOrdersPageData{
			Layout:       layout,
			Theme:        h.themeMeta(r.Context()),
			AccountNav:   storefrontAccountNav("orders"),
			Orders:       rows,
			EmptyMessage: "You have not placed any orders yet.",
			ClaimNotice:  layout.ClaimNotice,
		}
		h.applyGuestOrderNotice(r, customerID, &page)
		h.renderPage(w, r, "account_orders", page)
	}
}

func (h *StorefrontHandler) AccountOrderDetail() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.orders == nil || !h.hasTemplate(r.Context(), "account_order_detail") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		orderID := strings.TrimSpace(r.PathValue("orderId"))
		if orderID == "" {
			http.NotFound(w, r)
			return
		}
		o, err := h.orders.FindByID(r.Context(), orderID)
		if err != nil || o == nil || o.CustomerID != customerID {
			http.NotFound(w, r)
			return
		}
		page, err := h.buildAccountOrderDetailPage(w, r, o, customerID)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if r.URL.Query().Get("return_requested") == "1" {
			page.SuccessMessage = "Return request submitted. We will review it shortly."
		}
		h.renderPage(w, r, "account_order_detail", page)
	}
}

func (h *StorefrontHandler) AccountProfile() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil || !h.hasTemplate(r.Context(), "account_profile") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		profile, err := h.auth.Me(r.Context(), customerID)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		page := storefrontAccountProfilePage(h, w, r, profile)
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("updated") == "1" {
				page.SuccessMessage = "Profile updated."
			}
			h.renderPage(w, r, "account_profile", page)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		if _, err := h.auth.UpdateProfile(r.Context(), appAuth.UpdateProfileInput{
			CustomerID: customerID,
			FirstName:  r.FormValue("first_name"),
			LastName:   r.FormValue("last_name"),
		}); err != nil {
			page.ProfileErrorMessage = h.accountErrorMessage(r, err)
			h.renderPageStatus(w, r, "account_profile", page, storefrontAccountErrorStatus(err))
			return
		}
		http.Redirect(w, r, "/account/profile?updated=1", http.StatusSeeOther)
	}
}

func (h *StorefrontHandler) AccountSecurity() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil || !h.hasTemplate(r.Context(), "account_security") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		if !h.requireStorefrontVerifiedEmail(w, r, customerID, "/account/security") {
			return
		}
		if !h.requireStorefrontSecurityVerification(w, r, customerID, "/account/security") {
			return
		}
		profile, err := h.auth.Me(r.Context(), customerID)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		page := storefrontAccountSecurityPage(h, w, r, profile)
		if r.URL.Query().Get("email_change") == "sent" {
			page.EmailChangeMessage = "Check your new email address for a link to confirm the change. Your current email stays active until you confirm."
		}
		h.renderPage(w, r, "account_security", page)
	}
}

func (h *StorefrontHandler) AccountPassword() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil || !h.hasTemplate(r.Context(), "account_security") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		if !h.requireStorefrontVerifiedEmail(w, r, customerID, "/account/security") {
			return
		}
		if !h.requireStorefrontSecurityVerification(w, r, customerID, "/account/security") {
			return
		}
		profile, err := h.auth.Me(r.Context(), customerID)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		page := storefrontAccountSecurityPage(h, w, r, profile)
		err = h.auth.ChangePassword(r.Context(), appAuth.ChangePasswordInput{
			CustomerID:      customerID,
			CurrentPassword: r.FormValue("current_password"),
			NewPassword:     r.FormValue("new_password"),
		})
		if err != nil {
			page.PasswordErrorMessage = h.accountErrorMessage(r, err)
			h.renderPageStatus(w, r, "account_security", page, storefrontAccountErrorStatus(err))
			return
		}
		storefrontClearSecurityVerifyCookie(w, r)
		storefrontClearSessionCookie(w, r)
		http.Redirect(w, r, "/account/login?password_changed=1", http.StatusSeeOther)
	}
}

func (h *StorefrontHandler) AccountDelete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.account == nil || h.auth == nil || !h.hasTemplate(r.Context(), "account_security") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		if !h.requireStorefrontVerifiedEmail(w, r, customerID, "/account/security") {
			return
		}
		if !h.requireStorefrontSecurityVerification(w, r, customerID, "/account/security") {
			return
		}
		profile, err := h.auth.Me(r.Context(), customerID)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		page := storefrontAccountSecurityPage(h, w, r, profile)
		if !strings.EqualFold(strings.TrimSpace(r.FormValue("confirm_delete")), "delete") {
			page.DeleteErrorMessage = h.shopMessage(r.Context(), "Type DELETE to confirm account removal.")
			h.renderPageStatus(w, r, "account_security", page, http.StatusUnprocessableEntity)
			return
		}
		if err := h.account.DeleteAccount(r.Context(), customerID); err != nil {
			if apperror.Is(err, apperror.CodeValidation) {
				page.DeleteErrorMessage = customerErrorText(err)
				h.renderPageStatus(w, r, "account_security", page, http.StatusUnprocessableEntity)
				return
			}
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		storefrontClearSecurityVerifyCookie(w, r)
		storefrontClearSessionCookie(w, r)
		http.Redirect(w, r, "/account/register?account_deleted=1", http.StatusSeeOther)
	}
}

func storefrontSessionToken(r *http.Request) string {
	return storefrontsession.SessionTokenFromRequest(r)
}

func storefrontSetSessionCookie(w http.ResponseWriter, r *http.Request, token string, expiresAt time.Time) {
	maxAge := storefrontSessionCookieMaxAge
	if !expiresAt.IsZero() {
		seconds := int(time.Until(expiresAt).Seconds())
		if seconds > 0 {
			maxAge = seconds
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     storefrontsession.SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   httpshared.IsRequestSecure(r, nil),
		SameSite: http.SameSiteLaxMode,
	})
}

func storefrontClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     storefrontsession.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   httpshared.IsRequestSecure(r, nil),
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *StorefrontHandler) requireStorefrontAccount(w http.ResponseWriter, r *http.Request) (string, bool) {
	if storefrontCustomerID(r) == "" {
		redirectTo := storefrontSafeRedirectPath(r.URL.RequestURI(), "/account/orders")
		http.Redirect(w, r, "/account/login?redirect_to="+url.QueryEscape(redirectTo), http.StatusSeeOther)
		return "", false
	}
	return storefrontCustomerID(r), true
}

func storefrontAccountNav(current string) StorefrontAccountNavData {
	return StorefrontAccountNavData{
		OrdersURL:      "/account/orders",
		ReturnsURL:     "/account/returns",
		ProfileURL:     "/account/profile",
		AddressesURL:   "/account/addresses",
		PreferencesURL: "/account/preferences",
		SecurityURL:    "/account/security",
		Current:        strings.TrimSpace(current),
	}
}

func storefrontAccountProfilePage(h *StorefrontHandler, w http.ResponseWriter, r *http.Request, profile *customer.Customer) StorefrontAccountProfilePageData {
	return StorefrontAccountProfilePageData{
		Layout:     h.layoutDataBestEffort(w, r),
		Theme:      h.themeMeta(r.Context()),
		AccountNav: storefrontAccountNav("profile"),
		CSRFToken:  httpshared.CSRFToken(r),
		Email:      profile.Email,
		FirstName:  profile.FirstName,
		LastName:   profile.LastName,
	}
}

func storefrontAccountSecurityPage(h *StorefrontHandler, w http.ResponseWriter, r *http.Request, profile *customer.Customer) StorefrontAccountSecurityPageData {
	return StorefrontAccountSecurityPageData{
		Layout:     h.layoutDataBestEffort(w, r),
		Theme:      h.themeMeta(r.Context()),
		AccountNav: storefrontAccountNav("security"),
		CSRFToken:  httpshared.CSRFToken(r),
		Email:      profile.Email,
	}
}

func storefrontAccountOrderRow(loc locale.Formatter, o *order.Order) StorefrontAccountOrderRow {
	return StorefrontAccountOrderRow{
		ID:        o.ID,
		DateText:  loc.Date(o.CreatedAt),
		TotalText: storefrontOrderTotalText(loc, o),
		Status:    storefrontAccountOrderStatus(o.Status()),
		URL:       "/account/orders/" + o.ID,
	}
}

// storefrontOrderTotalText is the order total on account pages: goods +
// shipping + fees + tax, before store credit (the invoice total, PR-1913,
// PR-1927).
func storefrontOrderTotalText(money locale.Formatter, o *order.Order) string {
	grand, err := o.GrandTotal()
	if err != nil {
		return ""
	}
	return formatStorefrontMoney(money, grand.Amount(), grand.Currency())
}

func storefrontAccountOrderStatus(status order.OrderStatus) string {
	if status == "" {
		return ""
	}
	return strings.ToUpper(string(status[0])) + string(status[1:])
}

// accountErrorMessage is the text an account page shows for err: the
// shopper-facing message of a known error (apperror.Message, as checkout
// shows it: no code prefix, no wrapped detail), else a generic sorry text. The real
// error of the generic case is logged.
func (h *StorefrontHandler) accountErrorMessage(r *http.Request, err error) string {
	var appErr *apperror.Error
	if storefrontAccountErrorStatus(err) != http.StatusInternalServerError && errors.As(err, &appErr) && appErr.Message != "" {
		return h.shopMessage(r.Context(), appErr.Message)
	}
	h.log.Error("storefront.account.error", err, map[string]interface{}{
		"path": r.URL.Path,
	})
	return h.shopMessage(r.Context(), "Sorry, something went wrong. Please try again later.")
}

// shopMessage returns the active theme's wording for msg
// (theme.yaml storefront.messages), else msg as a sentence (PR-2121).
func (h *StorefrontHandler) shopMessage(ctx context.Context, msg string) string {
	if text, ok := h.themeMeta(ctx).Storefront.Message(msg); ok {
		return text
	}
	return tidyMessage(msg)
}

// tidyMessage turns a lower-case server text into a sentence: capital first
// letter, full stop unless it already ends with . ! ? or ….
func tidyMessage(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return ""
	}
	first, size := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(first)) + msg[size:]
	if !strings.ContainsAny(msg[len(msg)-1:], ".!?") && !strings.HasSuffix(msg, "…") {
		msg += "."
	}
	return msg
}

func storefrontAccountErrorStatus(err error) int {
	switch {
	case apperror.Is(err, apperror.CodeRateLimited):
		return http.StatusTooManyRequests
	case apperror.Is(err, apperror.CodeUnauthorized):
		return http.StatusUnauthorized
	case apperror.Is(err, apperror.CodeForbidden):
		return http.StatusForbidden
	case apperror.Is(err, apperror.CodeNotFound):
		return http.StatusNotFound
	case apperror.Is(err, apperror.CodeConflict), apperror.Is(err, apperror.CodeValidation):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}
