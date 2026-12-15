package storefront

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type layoutLocaleConfig map[string]interface{}

func (c layoutLocaleConfig) Get(_ context.Context, key string) (interface{}, error) {
	return c[key], nil
}

// PR-2216: templates get the store's first day of the week as
// .Layout.Locale.FirstDayOfWeek: the setting, else the store country's
// CLDR default, else monday without a store.
func TestLayoutData_LocaleFirstDayOfWeek(t *testing.T) {
	h := NewStorefrontHandler(nil, nil, nil, composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), nil)
	cfg := layoutLocaleConfig{"store::gb::locale.first_day_of_week": "saturday"}
	regional := httpshared.RegionalMiddleware(cfg, logger.NewWithWriter(io.Discard, "error"))
	for _, c := range []struct {
		name       string
		st         *store.Store
		middleware bool
		want       string
	}{
		{"pl default", &store.Store{ID: "pl", Language: "pl", Country: "PL"}, true, "monday"},
		{"us default", &store.Store{ID: "us", Language: "en", Country: "US"}, true, "sunday"},
		{"store setting", &store.Store{ID: "gb", Language: "en", Country: "GB"}, true, "saturday"},
		{"no middleware", &store.Store{ID: "us", Language: "en", Country: "US"}, false, "sunday"},
		{"no store", nil, true, "monday"},
	} {
		var got string
		inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = h.buildLayoutData(r, nil, false).Locale.FirstDayOfWeek
		})
		var next http.Handler = inner
		if c.middleware {
			next = regional(inner)
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.st != nil {
			req = req.WithContext(store.WithStore(req.Context(), c.st))
		}
		next.ServeHTTP(httptest.NewRecorder(), req)
		if got != c.want {
			t.Errorf("%s: FirstDayOfWeek = %q, want %q", c.name, got, c.want)
		}
	}
}
