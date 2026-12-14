package storefront_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/routing"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func newCatchAllRouter(repo *routerFakeRewriteRepo, h *storefront.RewriteHandler) http.Handler {
	router := httpshared.NewRouter()
	router.Handle("GET /{path...}", httpshared.ResolverMiddleware(repo, routerFakeLogger{})(h.Resolve()))
	return router.Handler()
}

func get404(t *testing.T, h http.Handler, path string) (code, message string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET %s status = %d, want 404, body=%s", path, rec.Code, rec.Body.String())
	}
	var resp struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp.Error.Code, resp.Error.Message
}

func TestRewriteRouting_StorefrontOff_RootNamesSwitch(t *testing.T) {
	h := newCatchAllRouter(&routerFakeRewriteRepo{}, storefront.NewRewriteHandler().WithStorefrontOffHint())
	code, msg := get404(t, h, "/")
	if code != "not_found" {
		t.Errorf("code = %q, want not_found", code)
	}
	if !strings.Contains(msg, "SHOPANDA_FRONTEND_ENABLED") || !strings.Contains(msg, "storefront is switched off") {
		t.Errorf("message = %q, want storefront-off hint naming SHOPANDA_FRONTEND_ENABLED", msg)
	}
}

func TestRewriteRouting_StorefrontOff_OtherPathsUnchanged(t *testing.T) {
	h := newCatchAllRouter(&routerFakeRewriteRepo{}, storefront.NewRewriteHandler().WithStorefrontOffHint())
	for _, path := range []string{"/api/v1/no-such-route", "/no-such-page"} {
		code, msg := get404(t, h, path)
		if code != "not_found" || msg != "page not found" {
			t.Errorf("GET %s = (%q, %q), want (not_found, page not found)", path, code, msg)
		}
	}
}

func TestRewriteRouting_NoHint_RootUnchanged(t *testing.T) {
	h := newCatchAllRouter(&routerFakeRewriteRepo{}, storefront.NewRewriteHandler())
	if _, msg := get404(t, h, "/"); msg != "page not found" {
		t.Errorf("message = %q, want page not found", msg)
	}
}

func TestRewriteRouting_StorefrontOff_RootRewriteStillResolves(t *testing.T) {
	rw := routing.NewURLRewriteFromDB("/", "page", "home-1")
	h := newCatchAllRouter(&routerFakeRewriteRepo{rewrites: map[string]*routing.URLRewrite{"/": rw}},
		storefront.NewRewriteHandler().WithStorefrontOffHint())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
}
