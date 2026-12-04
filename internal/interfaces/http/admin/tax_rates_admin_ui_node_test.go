package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAdminHandler_TaxRatesAdminUIScript(t *testing.T) {
	h := newAdminHandler(t)
	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := indexRec.Body.String()
	uiPos := strings.Index(index, `src="/admin/tax_rates_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load tax_rates_admin_ui.js before admin.js")
	}
	if !strings.Contains(index, `href="/admin/settings/tax"`) {
		t.Fatal("index.html must include Settings → Tax")
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/tax_rates_admin_ui.js", nil))
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Body.String(), "ShopandaTaxRatesAdminUI") {
		t.Fatalf("tax ui status = %d", jsRec.Code)
	}
	adminJS := httptest.NewRecorder()
	h.ServeHTTP(adminJS, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	body := adminJS.Body.String()
	if !strings.Contains(body, "/admin/settings/tax") || !strings.Contains(body, "renderTaxRatesPage") || !strings.Contains(body, "refreshAfterWrite") || !strings.Contains(body, "setTaxWriteLock") || !strings.Contains(body, "tax-rates-reload") || !strings.Contains(body, ".finally(") || !strings.Contains(body, "afterLoad") || !strings.Contains(body, "clearMessage") || !strings.Contains(body, "pageUpdateFailure") {
		t.Fatal("admin.js must register the Tax settings page, retry the list, lock writes, and reload a failed list")
	}
	fail := strings.Index(body, "if (!loaded.ok)")
	if fail < 0 {
		t.Fatal("admin.js must handle a failed tax rate load")
	}
	window := body[fail:]
	if len(window) > 280 {
		window = window[:280]
	}
	if !strings.Contains(window, "ratesHydrated = false") {
		t.Fatal("a failed tax reload must clear hydration before painting the form")
	}
}

func TestTaxRatesAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for tax settings UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "tax_rates_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test tax_rates_admin_ui_test.js: %v\n%s", err, out)
	}
}
