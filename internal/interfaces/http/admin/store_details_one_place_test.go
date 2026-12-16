package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestSettingsScopeUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for settings scope UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "settings_scope_ui_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test settings_scope_ui_test.js: %v\n%s", err, out)
	}
}

// jsFunction returns one top-level admin.js function's source.
func jsFunction(t *testing.T, src, name string) string {
	t.Helper()
	start := strings.Index(src, "\n    function "+name+"(")
	if start < 0 {
		t.Fatalf("admin.js missing function %s", name)
	}
	end := strings.Index(src[start+1:], "\n    function ")
	if end < 0 {
		return src[start:]
	}
	return src[start : start+1+end]
}

// PR-1971b: store details live on Store → Stores only. Domains, Languages
// and Currencies (copies of the Stores list) redirect there; Settings points
// there; every settings page with scope badges explains them.
func TestStoreDetails_OnePlace(t *testing.T) {
	page := readAdminDist(t, "index.html")
	for _, gone := range []string{"/admin/store/domains", "/admin/store/languages", "/admin/store/currencies"} {
		if strings.Contains(page, `href="`+gone+`"`) {
			t.Errorf("sidebar still links %s", gone)
		}
	}
	scopeAt := strings.Index(page, `src="/admin/settings_scope_ui.js"`)
	adminAt := strings.Index(page, `src="/admin/admin.js"`)
	if scopeAt < 0 || scopeAt > adminAt {
		t.Error("index.html must load settings_scope_ui.js before admin.js")
	}

	src := readAdminDist(t, "admin.js")
	for _, want := range []string{
		`"/admin/store/domains": "/admin/store",`,
		`"/admin/store/languages": "/admin/store",`,
		`"/admin/store/currencies": "/admin/store"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("ROUTE_REDIRECTS missing %s", want)
		}
	}
	route := jsFunction(t, src, "handleRoute")
	if !strings.Contains(route, "history.replaceState(null, \"\", ROUTE_REDIRECTS[path]);") || strings.Index(route, "ROUTE_REDIRECTS[path]") > strings.Index(route, "resolveRoute(path)") {
		t.Error("handleRoute must redirect before resolving the route")
	}
	for _, gone := range []string{`"/admin/store/domains": {`, `"/admin/store/languages": {`, `"/admin/store/currencies": {`, "settings-store-form"} {
		if strings.Contains(src, gone) {
			t.Errorf("admin.js still has %s", gone)
		}
	}
	if n := strings.Count(src, "storeInfoUI.generalStoreFieldsHTML()"); n != 1 {
		t.Errorf("store form rendered %d times, want only the Stores editor", n)
	}

	settings := jsFunction(t, src, "renderSettingsPage")
	if !strings.Contains(settings, "settingsScope.storeDetailsMovedHTML(adminScreenLink('/admin/store'))") {
		t.Error("Settings must point to Store → Stores for store details")
	}
	if !strings.Contains(jsFunction(t, src, "renderStoresGrid"), "esc(settingsScope.STORES_INTRO)") {
		t.Error("Stores must state its scope at the top")
	}
	editor := jsFunction(t, src, "renderStoreEditorForm")
	for _, want := range []string{
		"setupStorePriceCurrencyWarning(form, store);",
		"history.replaceState(null, \"\", storeInfoUI.storeEditHref(store.id));",
	} {
		if !strings.Contains(editor, want) {
			t.Errorf("store editor missing %q (price currency warning moved from Settings → Store)", want)
		}
	}
	if !strings.Contains(jsFunction(t, src, "renderSettingsScopeBanner"), "+ settingsScope.legendHTML();") {
		t.Error("scope banner must carry the badge legend")
	}
	if !strings.Contains(src, "opts.scopeNote = settingsScope.legendHTML() + renderFormScopeNote(") {
		t.Error("Tax (no banner) must carry the badge legend")
	}
	for _, banner := range []string{"shipping-scope-banner", "payments-scope-banner", "localization-scope-banner"} {
		if !strings.Contains(src, "renderSettingsScopeBanner(stores, activeScope, '"+banner+"')") {
			t.Errorf("%s must use the shared scope banner", banner)
		}
	}
}
