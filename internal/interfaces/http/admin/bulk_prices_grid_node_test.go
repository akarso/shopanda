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

// PR-1972b: index.html loads the Bulk Prices grid after the grid picker
// (whose paging helpers it uses) and the shared edit grid (PR-1972c), and
// before admin.js; node tests run here.
func TestBulkPricesGrid_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pickerPos := strings.Index(index, `src="/admin/product_grid_picker.js"`)
	editPos := strings.Index(index, `src="/admin/admin_edit_grid.js"`)
	gridPos := strings.Index(index, `src="/admin/bulk_prices_grid.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if pickerPos < 0 || editPos < pickerPos || gridPos < editPos || adminPos < gridPos {
		t.Fatal("index.html must load product_grid_picker.js, admin_edit_grid.js, bulk_prices_grid.js, then admin.js")
	}
	js := httptest.NewRecorder()
	h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, "/admin/bulk_prices_grid.js", nil))
	if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), "ShopandaBulkPricesGrid") {
		t.Fatalf("bulk_prices_grid.js: status %d", js.Code)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for Bulk Prices grid tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "bulk_prices_grid_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test bulk_prices_grid_test.js: %v\n%s", err, out)
	}
}
