package storefront_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/domain/translation"
)

// PR-2239: a stored page is tagged with its language chain, so saving
// merchant wording in pl purges pl and pl-PL pages.
func TestFullPageCache_TagsPageLanguage(t *testing.T) {
	backend := newFPCMemCache()
	router := newStorefrontRouter(fpcHandler(t, backend))
	req := httptest.NewRequest(http.MethodGet, "/products/widget", nil)
	req = req.WithContext(translation.WithLanguage(req.Context(), "pl-PL"))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if len(backend.tags) != 1 {
		t.Fatalf("stored pages = %d, want 1", len(backend.tags))
	}
	for _, tags := range backend.tags {
		got := map[string]bool{}
		for _, tag := range tags {
			got[tag] = true
		}
		for _, want := range []string{cacheapp.LanguageTag("pl-PL"), cacheapp.LanguageTag("pl"), "product:p1"} {
			if !got[want] {
				t.Errorf("tags %v lack %q", tags, want)
			}
		}
	}
}
