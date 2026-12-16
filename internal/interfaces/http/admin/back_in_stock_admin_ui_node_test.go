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

// PR-2114, PR-1918c2: index.html loads the back-in-stock grid after the
// grid picker and the pager (whose helpers it uses) and before admin.js;
// node tests run here.
func TestBackInStockAdminUI_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pos := func(name string) int { return strings.Index(index, `src="/admin/`+name+`"`) }
	picker, pager, bis, adminJS := pos("product_grid_picker.js"), pos("admin_pager.js"), pos("back_in_stock_admin_ui.js"), pos("admin.js")
	if picker < 0 || pager < 0 || bis < picker || bis < pager || adminJS < bis {
		t.Fatal("index.html must load back_in_stock_admin_ui.js after product_grid_picker.js and admin_pager.js, before admin.js")
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for back-in-stock admin UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "back_in_stock_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test back_in_stock_admin_ui_test.js: %v\n%s", err, out)
	}
}
