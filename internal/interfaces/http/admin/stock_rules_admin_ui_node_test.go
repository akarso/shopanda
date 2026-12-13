package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAdminHandler_StockRulesScript(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	uiPos := strings.Index(index, `src="/admin/stock_rules_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load stock_rules_admin_ui.js before admin.js")
	}
	if !strings.Contains(index, `href="/admin/settings/inventory"`) {
		t.Fatal("settings nav must link Inventory settings")
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/stock_rules_admin_ui.js", nil))
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Body.String(), "ShopandaStockRulesAdminUI") {
		t.Fatalf("stock_rules_admin_ui.js status = %d", jsRec.Code)
	}
}

func TestStockRulesAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for stock rules ui tests: %v", err)
	}
	_, file, _, _ := runtime.Caller(0)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "stock_rules_admin_ui_test.js")
	cmd.Dir = filepath.Dir(file)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test stock rules ui: %v\n%s", err, out)
	}
}
