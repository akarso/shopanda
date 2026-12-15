package main

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	slotsApp "github.com/akarso/shopanda/internal/application/slots"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/store"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// storefrontThemes keeps one theme engine per store with its own activation
// next to the default store's engine (PR-2220). The key "" is the default
// store; other keys are store IDs. It swaps engines on activation and on a
// dev-mode file change, and keeps the slot markers the union of every loaded
// theme.
type storefrontThemes struct {
	handler        *storefront.StorefrontHandler
	opts           []domtheme.Option
	strictMarkers  bool
	devMode        bool
	parentCtx      context.Context
	slots          *slotsApp.Registry
	clearCaches    func() error
	log            logger.Logger
	defaultStoreID string

	mu     sync.Mutex
	paths  map[string]string // key → theme path
	codes  map[string]string // key → theme code (full-page cache token)
	cancel map[string]context.CancelFunc
	gen    map[string]uint64
}

// load reads the theme at path with the storefront options; with strict
// slot markers an unknown anchor is an error, as at boot and activation.
func (t *storefrontThemes) load(path string) (*domtheme.Engine, error) {
	engine, err := themeapp.Load(path, t.opts...)
	if err != nil {
		return nil, err
	}
	if t.strictMarkers {
		anchors, err := themeapp.DeclaredAnchorsFromDir(path)
		if err != nil {
			return nil, err
		}
		if _, err := themeapp.ValidateDeclaredAnchors(anchors, true); err != nil {
			return nil, err
		}
	}
	return engine, nil
}

// key is "" for the default store (or any store when the process has no
// default store, as before PR-2220), else the store ID.
func (t *storefrontThemes) key(storeID string) string {
	if t.defaultStoreID == "" || storeID == t.defaultStoreID {
		return ""
	}
	return storeID
}

// bootDefault records the default store's engine, loaded by the caller.
func (t *storefrontThemes) bootDefault(path, code string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.paths[""] = path
	t.codes[""] = code
	t.handler.SetFPCThemeToken(code)
	t.watchLocked("", path)
}

// bootStores loads the theme of every other store with its own activation.
// A theme that does not load is logged and the store uses the default
// store's theme, so one broken store theme does not stop the shop.
func (t *storefrontThemes) bootStores(ctx context.Context, stores []store.Store, catalog *themeapp.Catalog) error {
	for _, st := range stores {
		key := t.key(st.ID)
		if key == "" {
			continue
		}
		code, err := catalog.ActiveCode(ctx, st.ID)
		if err != nil {
			return fmt.Errorf("theme resolve store %s: %w", st.ID, err)
		}
		if code == "" {
			continue
		}
		active, err := catalog.Resolve(ctx, st.ID)
		if err != nil {
			return fmt.Errorf("theme resolve store %s: %w", st.ID, err)
		}
		if active.Warning != "" {
			t.log.Warn("theme.resolve.fallback", map[string]interface{}{
				"store_id": st.ID, "code": active.Code, "path": active.Path, "warning": active.Warning,
			})
		}
		engine, err := t.load(active.Path)
		if err != nil {
			t.log.Warn("theme.store_load_failed", map[string]interface{}{
				"store_id": st.ID, "code": active.Code, "path": active.Path, "error": err.Error(),
			})
			continue
		}
		t.mu.Lock()
		t.setLocked(key, engine, active.Path, active.Code)
		t.mu.Unlock()
	}
	t.mu.Lock()
	t.refreshMarkersLocked()
	t.mu.Unlock()
	return nil
}

// activated swaps storeID's engine after an admin activation.
func (t *storefrontThemes) activated(storeID, path, code string) error {
	engine, err := t.load(path)
	if err != nil {
		return fmt.Errorf("theme reload after activate: %w", err)
	}
	t.mu.Lock()
	t.setLocked(t.key(storeID), engine, path, code)
	t.refreshMarkersLocked()
	t.mu.Unlock()
	if err := t.clearCaches(); err != nil {
		t.log.Warn("theme.activate.cache_purge_failed", map[string]interface{}{
			"store_id": storeID, "path": path, "code": code, "error": err.Error(),
		})
	}
	return nil
}

// setLocked installs engine for key and restarts its watcher. t.mu held.
func (t *storefrontThemes) setLocked(key string, engine *domtheme.Engine, path, code string) {
	t.gen[key]++ // in-flight watch callbacks of the old theme are dropped
	if key == "" {
		t.handler.ReplaceEngine(engine)
		t.handler.SetFPCThemeToken(code)
	} else {
		t.handler.SetStoreEngine(key, engine, code)
	}
	t.paths[key] = path
	t.codes[key] = code
	t.watchLocked(key, path)
}

// watchLocked (dev mode) reloads key's engine when files under dir change.
// t.mu held.
func (t *storefrontThemes) watchLocked(key, dir string) {
	if !t.devMode {
		return
	}
	if cancel := t.cancel[key]; cancel != nil {
		cancel()
	}
	t.gen[key]++
	gen := t.gen[key]
	parent := t.parentCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	t.cancel[key] = cancel
	go themeapp.WatchLoop(ctx, dir, time.Second, t.opts, func(e *domtheme.Engine) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if gen != t.gen[key] {
			return
		}
		if key == "" {
			t.handler.ReplaceEngine(e)
		} else {
			t.handler.SetStoreEngine(key, e, t.codes[key])
		}
		_ = t.clearCaches()
	}, t.log)
}

// refreshMarkersLocked sets the slot markers to the anchors of every loaded
// theme (dev-mode diagnostics for plugin slots). t.mu held.
func (t *storefrontThemes) refreshMarkersLocked() {
	if t.slots == nil {
		return
	}
	seen := map[string]struct{}{}
	var anchors []string
	for _, path := range t.paths {
		list, err := themeapp.DeclaredAnchorsFromDir(path)
		if err != nil {
			continue
		}
		for _, a := range list {
			if _, ok := seen[a]; !ok {
				seen[a] = struct{}{}
				anchors = append(anchors, a)
			}
		}
	}
	sort.Strings(anchors)
	t.slots.SetThemeMarkers(anchors)
}
