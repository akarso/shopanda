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

func TestAdminHandler_CheckoutMethodsAdminUIScript(t *testing.T) {
	h := newAdminHandler(t)

	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if indexRec.Code != http.StatusOK {
		t.Fatalf("index status = %d", indexRec.Code)
	}
	index := indexRec.Body.String()
	uiPos := strings.Index(index, `src="/admin/checkout_methods_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load checkout_methods_admin_ui.js before admin.js")
	}

	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/checkout_methods_admin_ui.js", nil))
	if jsRec.Code != http.StatusOK {
		t.Fatalf("checkout_methods_admin_ui.js status = %d", jsRec.Code)
	}
	for _, expected := range []string{"ShopandaCheckoutMethodsAdminUI", "methodsTableHTML", "buildUpdatePayload", "parseMoneyInput"} {
		if !strings.Contains(jsRec.Body.String(), expected) {
			t.Fatalf("expected %q in checkout_methods_admin_ui.js", expected)
		}
	}

	adminJS := httptest.NewRecorder()
	h.ServeHTTP(adminJS, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	for _, expected := range []string{"Shipping methods", "loadCheckoutMethodsPanel('shipping'", "Payment methods", "loadCheckoutMethodsPanel('payment'",
		"page script is missing. Reload the page.", "page script is out of date. Reload the page", "checkoutMethodsUI.apiVersion !== 3",
		"Refund API is not available. Stripe must be installed and keyed in the server environment; ask your technical operator."} {
		if !strings.Contains(adminJS.Body.String(), expected) {
			t.Fatalf("expected %q in admin.js", expected)
		}
	}
	body := adminJS.Body.String()
	start := strings.Index(body, "function renderPaymentSettingsPage")
	if start < 0 {
		t.Fatal("renderPaymentSettingsPage missing")
	}
	page := body[start:]
	if end := strings.Index(page, "var emailTemplatesUI"); end > 0 {
		page = page[:end]
	}
	methods := strings.Index(page, `id="payment-methods-panel"`)
	currency := strings.Index(page, `id="settings-currency-form"`)
	if methods < 0 || currency < 0 || methods > currency {
		t.Fatal("Payment methods section must come before Currency & Display on the payments page")
	}
	for _, id := range []string{`id="payment-methods-msg"`, `loadCheckoutMethodsPanel('payment', 'payment-methods-panel', 'payment-methods-msg'`} {
		if !strings.Contains(page, id) {
			t.Fatalf("payments page missing %q", id)
		}
	}
}

func TestCheckoutMethodsAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for checkout methods UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "checkout_methods_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test checkout_methods_admin_ui_test.js: %v\n%s", err, out)
	}
}
