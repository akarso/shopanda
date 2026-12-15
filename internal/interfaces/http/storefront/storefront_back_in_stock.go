package storefront

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/backinstock"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// backInStockService is what the storefront needs from backinstock.Service
// (PR-1984).
type backInStockService interface {
	Offered(ctx context.Context, productID string) bool
	Subscribe(ctx context.Context, in backinstock.SubscribeInput) (inventory.SubscriptionStatus, error)
	Confirm(ctx context.Context, token string) error
	Unsubscribe(ctx context.Context, token string) error
}

// BackInStockConsentText is the wording a guest agrees to; it is stored
// with the subscription.
const BackInStockConsentText = "I agree to get one email from this shop when this product is back in stock. I can unsubscribe at any time."

// WithBackInStock enables the "Notify me" form on product pages with no
// stock and the /back-in-stock routes. Nil turns them off.
func (h *StorefrontHandler) WithBackInStock(svc backInStockService) *StorefrontHandler {
	h.backInStock = svc
	return h
}

// StorefrontNotifyForm is the "Notify me" form on a product page.
type StorefrontNotifyForm struct {
	ProductID   string
	SignedIn    bool // one click, account email
	ConsentText string
}

// StorefrontBackInStockPageData is the result page of a sign-up, a
// confirmation or an unsubscribe.
type StorefrontBackInStockPageData struct {
	Layout      StorefrontLayoutData
	Theme       theme.Theme
	Title       string
	Message     string
	IsError     bool
	BackURL     string
	Action      string // POST target of the confirm/unsubscribe button
	Token       string
	ButtonLabel string
}

// notifyForm returns the form for a product page, or nil.
func (h *StorefrontHandler) notifyForm(r *http.Request, productID string, stockKnown, inStock, backorder bool) *StorefrontNotifyForm {
	if h.backInStock == nil || !stockKnown || inStock || backorder || productID == "" {
		return nil
	}
	if !h.backInStock.Offered(r.Context(), productID) {
		return nil
	}
	return &StorefrontNotifyForm{
		ProductID:   productID,
		SignedIn:    storefrontCustomerID(r) != "",
		ConsentText: BackInStockConsentText,
	}
}

func (h *StorefrontHandler) renderBackInStock(w http.ResponseWriter, r *http.Request, page StorefrontBackInStockPageData, status int) {
	w.Header().Set("Cache-Control", "no-store")
	page.Layout = h.layoutDataBestEffort(w, r)
	page.Theme = h.themeMeta(r.Context())
	if page.BackURL == "" {
		page.BackURL = "/"
	}
	h.renderPageStatus(w, r, "back_in_stock", page, status)
}

// BackInStockSubscribe handles POST /back-in-stock.
func (h *StorefrontHandler) BackInStockSubscribe() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.backInStock == nil || !h.hasTemplate(r.Context(), "back_in_stock") {
			http.NotFound(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		productID := strings.TrimSpace(r.PostFormValue("product_id"))
		back := storefrontSafeRedirectPath(r.PostFormValue("redirect_to"), "/")
		in := backinstock.SubscribeInput{
			ProductID:   productID,
			CustomerID:  storefrontCustomerID(r),
			Email:       r.PostFormValue("email"),
			Consent:     r.PostFormValue("consent") == "1",
			ConsentText: BackInStockConsentText,
		}
		if st := store.FromContext(r.Context()); st != nil {
			in.StoreID = st.ID
		}
		if lang, ok := translation.LanguageOK(r.Context()); ok {
			in.Language = lang
		}
		status, err := h.backInStock.Subscribe(r.Context(), in)
		page := StorefrontBackInStockPageData{Title: h.T(r.Context(), "Back-in-stock alert"), BackURL: back}
		if err != nil {
			page.IsError = true
			page.Message = h.backInStockErrorMessage(r.Context(), err)
			h.renderBackInStock(w, r, page, backInStockErrorStatus(err))
			return
		}
		if status == inventory.SubscriptionPending {
			page.Message = h.T(r.Context(), "Check your inbox: we sent a link to confirm the alert.")
		} else {
			page.Message = h.T(r.Context(), "Done. We will email you once when the product is back in stock.")
		}
		h.renderBackInStock(w, r, page, http.StatusOK)
	}
}

// BackInStockConfirm handles GET and POST /back-in-stock/confirm. GET only
// shows a button so link scanners cannot confirm for the shopper.
func (h *StorefrontHandler) BackInStockConfirm() http.HandlerFunc {
	return h.backInStockTokenAction("/back-in-stock/confirm", func(tx storefrontText) backInStockWords {
		return backInStockWords{
			button: tx.T("Confirm the alert"),
			prompt: tx.T("Confirm that you want one email when the product is back in stock."),
			done:   tx.T("Your alert is confirmed. We will email you once when the product is back."),
		}
	}, func(ctx context.Context, token string) error { return h.backInStock.Confirm(ctx, token) })
}

// BackInStockUnsubscribe handles GET and POST /back-in-stock/unsubscribe.
func (h *StorefrontHandler) BackInStockUnsubscribe() http.HandlerFunc {
	return h.backInStockTokenAction("/back-in-stock/unsubscribe", func(tx storefrontText) backInStockWords {
		return backInStockWords{
			button: tx.T("Unsubscribe"),
			prompt: tx.T("Stop this back-in-stock alert?"),
			done:   tx.T("You are unsubscribed. You will not get this alert."),
		}
	}, func(ctx context.Context, token string) error { return h.backInStock.Unsubscribe(ctx, token) })
}

// backInStockWords is the text of a token page, in the request language.
type backInStockWords struct{ button, prompt, done string }

func (h *StorefrontHandler) backInStockTokenAction(action string, words func(storefrontText) backInStockWords, run func(context.Context, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		text := words(h.text(r.Context()))
		button, prompt, done := text.button, text.prompt, text.done
		if h.backInStock == nil || !h.hasTemplate(r.Context(), "back_in_stock") {
			http.NotFound(w, r)
			return
		}
		page := StorefrontBackInStockPageData{Title: h.T(r.Context(), "Back-in-stock alert")}
		if r.Method == http.MethodGet {
			token := strings.TrimSpace(r.URL.Query().Get("token"))
			if token == "" {
				http.NotFound(w, r)
				return
			}
			page.Message, page.Action, page.Token, page.ButtonLabel = prompt, action, token, button
			h.renderBackInStock(w, r, page, http.StatusOK)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		if err := run(r.Context(), strings.TrimSpace(r.PostFormValue("token"))); err != nil {
			page.IsError = true
			page.Message = h.backInStockErrorMessage(r.Context(), err)
			h.renderBackInStock(w, r, page, backInStockErrorStatus(err))
			return
		}
		page.Message = done
		h.renderBackInStock(w, r, page, http.StatusOK)
	}
}

// backInStockErrorMessage shows shopper-safe messages; anything else is
// generic.
func (h *StorefrontHandler) backInStockErrorMessage(ctx context.Context, err error) string {
	var appErr *apperror.Error
	if errors.As(err, &appErr) && (appErr.Code == apperror.CodeValidation || appErr.Code == apperror.CodeRateLimited || appErr.Code == apperror.CodeNotFound) {
		return h.customerErrorText(ctx, err)
	}
	return h.T(ctx, "Something went wrong. Please try again later.")
}

func backInStockErrorStatus(err error) int {
	switch {
	case apperror.Is(err, apperror.CodeValidation):
		return http.StatusUnprocessableEntity
	case apperror.Is(err, apperror.CodeRateLimited):
		return http.StatusTooManyRequests
	case apperror.Is(err, apperror.CodeNotFound):
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}
