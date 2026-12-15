package shared

import (
	"context"
	"net/http"
	"sync"

	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type regionalKey struct{}

// regionalMemo resolves the request store's regional settings once, on
// first use, so routes that format nothing read no config.
type regionalMemo struct {
	cfg      locale.ConfigGetter
	log      logger.Logger
	once     sync.Once
	settings locale.Settings
	ok       bool
}

// RegionalMiddleware makes the regional settings of the request store
// (PR-2210) available through RegionalSettings. Register it after
// StoreMiddleware.
func RegionalMiddleware(cfg locale.ConfigGetter, log logger.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			memo := &regionalMemo{cfg: cfg, log: log}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), regionalKey{}, memo)))
		})
	}
}

// RegionalSettings returns the regional settings of the request store. ok
// is false without a store or without RegionalMiddleware. A config error is
// logged and gives the store defaults.
func RegionalSettings(ctx context.Context) (locale.Settings, bool) {
	memo, _ := ctx.Value(regionalKey{}).(*regionalMemo)
	if memo == nil {
		return locale.Settings{}, false
	}
	memo.once.Do(func() {
		st := store.FromContext(ctx)
		if st == nil {
			return
		}
		ref := locale.StoreRef{ID: st.ID, Language: st.Language, Country: st.Country}
		s, err := locale.ResolveSettings(ctx, memo.cfg, ref)
		if err != nil {
			memo.log.Error("locale.settings.resolve", err, map[string]interface{}{"store_id": st.ID})
			s = locale.DefaultSettings(ref)
		}
		memo.settings, memo.ok = s, true
	})
	return memo.settings, memo.ok
}
