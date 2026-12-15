package storefront

import (
	"context"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
)

// storeEngine is the theme of a store with its own activation (PR-2220).
type storeEngine struct {
	engine *theme.Engine
	token  string // theme code; namespaces full-page cache keys
}

// theme returns the engine of the request store (store.FromContext): its
// own activated theme, else the default store's engine.
func (h *StorefrontHandler) theme(ctx context.Context) *theme.Engine {
	if h == nil {
		return nil
	}
	h.engineMu.RLock()
	defer h.engineMu.RUnlock()
	if se, ok := h.storeEngineLocked(ctx); ok {
		return se.engine
	}
	return h.engine
}

func (h *StorefrontHandler) storeEngineLocked(ctx context.Context) (storeEngine, bool) {
	if len(h.storeEngines) == 0 || ctx == nil {
		return storeEngine{}, false
	}
	st := store.FromContext(ctx)
	if st == nil {
		return storeEngine{}, false
	}
	se, ok := h.storeEngines[st.ID]
	return se, ok
}

// ReplaceEngine swaps the default store's theme (dev-mode watch / theme
// activate). Stores without their own theme use it.
func (h *StorefrontHandler) ReplaceEngine(e *theme.Engine) {
	if h == nil || e == nil {
		return
	}
	h.engineMu.Lock()
	h.engine = e
	h.engineMu.Unlock()
}

// SetStoreEngine gives storeID its own theme (PR-2220), with token the theme
// code for full-page cache keys. A nil engine removes it: the store then
// uses the default store's theme.
func (h *StorefrontHandler) SetStoreEngine(storeID string, e *theme.Engine, token string) {
	if h == nil {
		return
	}
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return
	}
	h.engineMu.Lock()
	defer h.engineMu.Unlock()
	if e == nil {
		delete(h.storeEngines, storeID)
		return
	}
	if h.storeEngines == nil {
		h.storeEngines = make(map[string]storeEngine)
	}
	h.storeEngines[storeID] = storeEngine{engine: e, token: strings.TrimSpace(token)}
}

// SetFPCThemeToken namespaces full-page cache keys by the default store's
// theme code so a replica still on an old engine cannot refill keys for a
// new theme. Stores with their own theme use the token of SetStoreEngine.
func (h *StorefrontHandler) SetFPCThemeToken(token string) {
	if h == nil {
		return
	}
	h.fpcThemeMu.Lock()
	h.fpcThemeToken = strings.TrimSpace(token)
	h.fpcThemeMu.Unlock()
}

func (h *StorefrontHandler) fpcThemeTokenValue(ctx context.Context) string {
	if h == nil {
		return ""
	}
	h.engineMu.RLock()
	se, ok := h.storeEngineLocked(ctx)
	h.engineMu.RUnlock()
	if ok {
		return se.token
	}
	h.fpcThemeMu.RLock()
	defer h.fpcThemeMu.RUnlock()
	return h.fpcThemeToken
}

func (h *StorefrontHandler) hasTemplate(ctx context.Context, name string) bool {
	e := h.theme(ctx)
	return e != nil && e.HasTemplate(name)
}

func (h *StorefrontHandler) themeMeta(ctx context.Context) theme.Theme {
	e := h.theme(ctx)
	if e == nil {
		return theme.Theme{}
	}
	return e.Theme()
}

// ThemeStaticRoots returns the inherited static directories of the request
// store's theme (PR-2220: the store from the Host, as for pages).
func (h *StorefrontHandler) ThemeStaticRoots(r *http.Request) []string {
	var ctx context.Context
	if r != nil {
		ctx = r.Context()
	}
	e := h.theme(ctx)
	if e == nil {
		return nil
	}
	return e.StaticRoots()
}
