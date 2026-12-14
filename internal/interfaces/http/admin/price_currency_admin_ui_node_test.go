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

func TestAdminHandler_PriceCurrencyAdminUIScript(t *testing.T) {
	h := newAdminHandler(t)
	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := indexRec.Body.String()
	uiPos := strings.Index(index, `src="/admin/price_currency_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load price_currency_admin_ui.js before admin.js")
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/price_currency_admin_ui.js", nil))
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Body.String(), "ShopandaPriceCurrencyAdminUI") {
		t.Fatalf("price currency ui status = %d", jsRec.Code)
	}
	adminJS := httptest.NewRecorder()
	h.ServeHTTP(adminJS, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	body := adminJS.Body.String()
	if !strings.Contains(body, "setupStorePriceCurrencyWarning(form, store);") || !strings.Contains(body, "ui.confirmText(mix)") || !strings.Contains(body, "currency: mix.store_currency") {
		t.Fatal("admin.js must show the price currency warning on Settings → Store and confirm before relabel")
	}
}

func TestPriceCurrencyAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for price currency UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "price_currency_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test price_currency_admin_ui_test.js: %v\n%s", err, out)
	}
}
