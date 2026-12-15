package shared_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type countingConfig struct {
	mu     sync.Mutex
	values map[string]interface{}
	err    error
	calls  int
}

func (c *countingConfig) Get(_ context.Context, key string) (interface{}, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return c.values[key], nil
}

func serveRegional(t *testing.T, cfg locale.ConfigGetter, st *store.Store, h func(r *http.Request)) {
	t.Helper()
	mw := shared.RegionalMiddleware(cfg, logger.NewWithWriter(io.Discard, "error"))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if st != nil {
		req = req.WithContext(store.WithStore(req.Context(), st))
	}
	mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { h(r) })).ServeHTTP(httptest.NewRecorder(), req)
}

func TestRegionalMiddleware_ResolvesOnFirstUseOnly(t *testing.T) {
	cfg := &countingConfig{values: map[string]interface{}{
		"store::s1::locale.time_zone": "America/New_York",
		"locale.format":               "en-GB",
	}}
	serveRegional(t, cfg, &store.Store{ID: "s1", Language: "en", Country: "US"}, func(r *http.Request) {
		if cfg.calls != 0 {
			t.Fatalf("config read before use: %d calls", cfg.calls)
		}
		s, ok := shared.RegionalSettings(r.Context())
		if !ok {
			t.Fatal("no settings for a request with a store")
		}
		if s.TimeZone.String() != "America/New_York" || s.Format != "en-GB" || s.WeightUnit != locale.WeightLb {
			t.Fatalf("settings = %+v", s)
		}
		calls := cfg.calls
		if _, ok := shared.RegionalSettings(r.Context()); !ok || cfg.calls != calls {
			t.Fatalf("second use read config again: %d → %d calls", calls, cfg.calls)
		}
	})
}

func TestRegionalMiddleware_NoStore(t *testing.T) {
	serveRegional(t, &countingConfig{}, nil, func(r *http.Request) {
		if _, ok := shared.RegionalSettings(r.Context()); ok {
			t.Fatal("settings without a store")
		}
	})
	if _, ok := shared.RegionalSettings(context.Background()); ok {
		t.Fatal("settings without the middleware")
	}
}

func TestRegionalMiddleware_ConfigErrorUsesDefaults(t *testing.T) {
	cfg := &countingConfig{err: errors.New("db down")}
	serveRegional(t, cfg, &store.Store{ID: "s1", Language: "pl", Country: "PL"}, func(r *http.Request) {
		s, ok := shared.RegionalSettings(r.Context())
		if !ok {
			t.Fatal("no settings")
		}
		if s.Format != "pl-PL" || s.TimeZone.String() != locale.DefaultTimeZone {
			t.Fatalf("settings = %+v, want store defaults", s)
		}
	})
}
