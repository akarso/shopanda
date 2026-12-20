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

// PR-1918e: index.html loads the promotions grid after the grid picker and
// the pager (whose helpers it uses) and before admin.js; node tests run
// here.
func TestPromotionsGrid_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pos := func(name string) int { return strings.Index(index, `src="/admin/`+name+`"`) }
	picker, pager, promotions, adminJS := pos("product_grid_picker.js"), pos("admin_pager.js"), pos("promotions_grid.js"), pos("admin.js")
	if picker < 0 || pager < 0 || promotions < picker || promotions < pager || adminJS < promotions {
		t.Fatal("index.html must load promotions_grid.js after product_grid_picker.js and admin_pager.js, before admin.js")
	}
	js := httptest.NewRecorder()
	h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, "/admin/promotions_grid.js", nil))
	if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), "ShopandaPromotionsGrid") {
		t.Fatalf("/admin/promotions_grid.js: status %d", js.Code)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for Promotions grid tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "promotions_grid_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test promotions_grid_test.js: %v\n%s", err, out)
	}
}
