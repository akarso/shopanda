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

// PR-1972c: index.html loads the Inventory grid after the shared edit grid
// and before admin.js; node tests run here.
func TestInventoryGrid_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	editPos := strings.Index(index, `src="/admin/admin_edit_grid.js"`)
	gridPos := strings.Index(index, `src="/admin/inventory_grid.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if editPos < 0 || gridPos < editPos || adminPos < gridPos {
		t.Fatal("index.html must load admin_edit_grid.js, then inventory_grid.js, then admin.js")
	}
	for path, global := range map[string]string{
		"/admin/admin_edit_grid.js": "ShopandaAdminEditGrid",
		"/admin/inventory_grid.js":  "ShopandaInventoryGrid",
	} {
		js := httptest.NewRecorder()
		h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, path, nil))
		if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), global) {
			t.Fatalf("%s: status %d", path, js.Code)
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for Inventory grid tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "inventory_grid_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test inventory_grid_test.js: %v\n%s", err, out)
	}
}
