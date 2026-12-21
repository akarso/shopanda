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

// PR-1997b: index.html loads the shared batch form before the product
// batch UI, and the customers grid after the grid picker (whose helpers it
// uses) and before admin.js; node tests run here.
func TestCustomersGrid_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pos := func(name string) int { return strings.Index(index, `src="/admin/`+name+`"`) }
	form, product, picker, customers, adminJS := pos("batch_change_form.js"), pos("product_batch_attributes_ui.js"), pos("product_grid_picker.js"), pos("customers_grid.js"), pos("admin.js")
	if form < 0 || product < form || picker < 0 || customers < picker || customers < form || adminJS < customers {
		t.Fatal("index.html must load batch_change_form.js before product_batch_attributes_ui.js, and customers_grid.js after it and product_grid_picker.js, before admin.js")
	}
	for path, global := range map[string]string{
		"/admin/batch_change_form.js": "ShopandaBatchChangeForm",
		"/admin/customers_grid.js":    "ShopandaCustomersGrid",
	} {
		js := httptest.NewRecorder()
		h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, path, nil))
		if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), global) {
			t.Fatalf("%s: status %d", path, js.Code)
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for Customers grid tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "customers_grid_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test customers_grid_test.js: %v\n%s", err, out)
	}
}
