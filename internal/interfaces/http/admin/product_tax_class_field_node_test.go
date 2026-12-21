package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1913e: tax class select on the product form.
func TestProductTaxClassField_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product tax class field tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_tax_class_field_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_tax_class_field_test.js: %v\n%s", err, out)
	}
}

func TestProductTaxClassField_ProductFormWiring(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(index)
	modPos := strings.Index(page, `src="/admin/product_tax_class_field.js"`)
	ratesPos := strings.Index(page, `src="/admin/tax_rates_admin_ui.js"`)
	adminPos := strings.Index(page, `src="/admin/admin.js"`)
	if modPos < 0 || ratesPos < 0 || ratesPos > modPos || modPos > adminPos {
		t.Fatal("index.html must load tax_rates_admin_ui.js, then product_tax_class_field.js, before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"productTaxClassFieldHTML(product)", "appendProductTaxClassPayload(form, payload)", `tax_class: String(pick(raw, "tax_class", "TaxClass")`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("admin.js missing %q", want)
		}
	}
}
