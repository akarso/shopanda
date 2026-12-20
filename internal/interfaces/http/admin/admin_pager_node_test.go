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

// PR-1918h: index.html loads the shared pager before admin.js; node tests
// run here.
func TestAdminPager_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pagerPos := strings.Index(index, `src="/admin/admin_pager.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if pagerPos < 0 || adminPos < pagerPos {
		t.Fatal("index.html must load admin_pager.js before admin.js")
	}
	js := httptest.NewRecorder()
	h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, "/admin/admin_pager.js", nil))
	if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), "ShopandaAdminPager") {
		t.Fatalf("admin_pager.js: status %d", js.Code)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin pager tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "admin_pager_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test admin_pager_test.js: %v\n%s", err, out)
	}
}
