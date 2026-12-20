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

// PR-1918f: index.html loads the pages grid after the grid picker and
// the pager (whose helpers it uses) and before admin.js; node tests run
// here.
func TestPagesGrid_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pos := func(name string) int { return strings.Index(index, `src="/admin/`+name+`"`) }
	picker, pager, pagesJS, adminJS := pos("product_grid_picker.js"), pos("admin_pager.js"), pos("pages_grid.js"), pos("admin.js")
	if picker < 0 || pager < 0 || pagesJS < picker || pagesJS < pager || adminJS < pagesJS {
		t.Fatal("index.html must load pages_grid.js after product_grid_picker.js and admin_pager.js, before admin.js")
	}
	js := httptest.NewRecorder()
	h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, "/admin/pages_grid.js", nil))
	if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), "ShopandaPagesGrid") {
		t.Fatalf("/admin/pages_grid.js: status %d", js.Code)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for Pages grid tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "pages_grid_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test pages_grid_test.js: %v\n%s", err, out)
	}
}
