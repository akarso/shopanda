package admin

import (
	"context"
	"sort"
)

// WithAfterSave runs fn after a successful settings save with the saved keys
// (unscoped names, sorted). Used to purge cached storefront pages that a
// setting changes (PR-1979 recommendation switches). An error from fn is
// returned to the client; the values stay saved.
func (h *ConfigAdminHandler) WithAfterSave(fn func(ctx context.Context, keys []string) error) *ConfigAdminHandler {
	if h != nil {
		h.afterSave = fn
	}
	return h
}

func (h *ConfigAdminHandler) runAfterSave(ctx context.Context, entries map[string]interface{}) error {
	if h.afterSave == nil || len(entries) == 0 {
		return nil
	}
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return h.afterSave(context.WithoutCancel(ctx), keys)
}
