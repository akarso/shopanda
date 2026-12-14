package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/backinstock"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeBackInStock struct {
	got       backinstock.SubscribeInput
	err       error
	confirmed string
}

func (f *fakeBackInStock) Offered(context.Context, string) bool { return true }
func (f *fakeBackInStock) Subscribe(_ context.Context, in backinstock.SubscribeInput) (inventory.SubscriptionStatus, error) {
	f.got = in
	if f.err != nil {
		return "", f.err
	}
	return inventory.SubscriptionPending, nil
}
func (f *fakeBackInStock) Confirm(_ context.Context, token string) error {
	f.confirmed = token
	return nil
}
func (f *fakeBackInStock) Unsubscribe(context.Context, string) error { return nil }

func backInStockHandler(t *testing.T, svc *fakeBackInStock) *storefront.StorefrontHandler {
	t.Helper()
	return storefront.NewStorefrontHandler(loadDefaultTheme(t), &mockStorefrontRepo{}, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), nil).
		WithBackInStock(svc)
}

func postForm(h http.HandlerFunc, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

// PR-1984: a guest sign-up is a plain form post (no JS) that asks the
// shopper to confirm by email.
func TestBackInStock_GuestSubscribe(t *testing.T) {
	svc := &fakeBackInStock{}
	h := backInStockHandler(t, svc)
	rec := postForm(h.BackInStockSubscribe(), "/back-in-stock", url.Values{
		"product_id": {"p1"}, "email": {"g@example.test"}, "consent": {"1"}, "redirect_to": {"/products/mug"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Check your inbox") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if svc.got.ProductID != "p1" || svc.got.Email != "g@example.test" || !svc.got.Consent || svc.got.ConsentText == "" {
		t.Fatalf("input = %+v", svc.got)
	}
	if !strings.Contains(rec.Body.String(), `href="/products/mug"`) {
		t.Fatal("result page must link back to the product")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("result page must not be cached")
	}
	svc.err = apperror.RateLimited("Too many alert requests for this address. Try again later.")
	rec = postForm(h.BackInStockSubscribe(), "/back-in-stock", url.Values{"product_id": {"p1"}, "email": {"g@example.test"}, "consent": {"1"}})
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "Too many alert requests") {
		t.Fatalf("rate limited: %d %s", rec.Code, rec.Body.String())
	}
}

// PR-1984: the confirmation link only shows a button; the POST confirms.
func TestBackInStock_ConfirmNeedsPost(t *testing.T) {
	svc := &fakeBackInStock{}
	h := backInStockHandler(t, svc)
	rec := httptest.NewRecorder()
	h.BackInStockConfirm()(rec, httptest.NewRequest(http.MethodGet, "/back-in-stock/confirm?token=abc", nil))
	if rec.Code != http.StatusOK || svc.confirmed != "" || !strings.Contains(rec.Body.String(), `name="token" value="abc"`) {
		t.Fatalf("GET: %d confirmed=%q", rec.Code, svc.confirmed)
	}
	rec = postForm(h.BackInStockConfirm(), "/back-in-stock/confirm", url.Values{"token": {"abc"}})
	if rec.Code != http.StatusOK || svc.confirmed != "abc" || !strings.Contains(rec.Body.String(), "Your alert is confirmed") {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body.String())
	}
}

// PR-1984: product page form for guests (email + consent) and signed-in
// shoppers (one button).
func TestProductPage_NotifyForm(t *testing.T) {
	page := func(signedIn bool) string {
		return renderProductPage(t, storefront.StorefrontProductPageData{
			ProductContext: &composition.ProductContext{Product: &catalog.Product{ID: "p1", Name: "Mug", Slug: "mug"}},
			StockKnown:     true,
			Availability:   "Out of stock",
			CartForm:       &storefront.StorefrontCartFormData{Action: "/cart/add", VariantID: "v1", Quantity: 1},
			NotifyForm:     &storefront.StorefrontNotifyForm{ProductID: "p1", SignedIn: signedIn, ConsentText: storefront.BackInStockConsentText},
		})
	}
	guest := page(false)
	for _, needle := range []string{`action="/back-in-stock" method="post"`, `name="email"`, `name="consent" value="1" required`, `name="redirect_to" value="/products/mug"`} {
		if !strings.Contains(guest, needle) {
			t.Fatalf("guest form missing %q", needle)
		}
	}
	member := page(true)
	if strings.Contains(member, `name="email"`) || !strings.Contains(member, `action="/back-in-stock"`) {
		t.Fatal("signed-in form must be one button without an email field")
	}
	none := renderProductPage(t, storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{Product: &catalog.Product{ID: "p1", Name: "Mug", Slug: "mug"}},
		CartForm:       &storefront.StorefrontCartFormData{Action: "/cart/add", VariantID: "v1", Quantity: 1},
	})
	if strings.Contains(none, "/back-in-stock") {
		t.Fatal("no form without NotifyForm")
	}
}

// PR-2125: the sign-up carries the request's store and page language so its
// emails use that store and language.
func TestBackInStock_SubscribeCarriesStoreAndLanguage(t *testing.T) {
	svc := &fakeBackInStock{}
	h := backInStockHandler(t, svc)
	req := httptest.NewRequest(http.MethodPost, "/back-in-stock", strings.NewReader(url.Values{
		"product_id": {"p1"}, "email": {"g@example.test"}, "consent": {"1"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := store.WithStore(req.Context(), &store.Store{ID: "store-pl", Language: "pl"})
	ctx = translation.WithLanguage(ctx, "pl-PL")
	rec := httptest.NewRecorder()
	h.BackInStockSubscribe()(rec, req.WithContext(ctx))
	if rec.Code != http.StatusOK || svc.got.StoreID != "store-pl" || svc.got.Language != "pl-PL" {
		t.Fatalf("status %d input %+v", rec.Code, svc.got)
	}

	rec = postForm(h.BackInStockSubscribe(), "/back-in-stock", url.Values{"product_id": {"p1"}, "email": {"g@example.test"}, "consent": {"1"}})
	if svc.got.StoreID != "" || svc.got.Language != "" {
		t.Fatalf("no store/language in context: input %+v", svc.got)
	}
}
