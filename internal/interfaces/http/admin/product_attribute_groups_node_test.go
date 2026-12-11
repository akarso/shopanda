package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1993: attribute group sections on the product form.
func TestProductAttributeGroups_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product attribute group tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_attribute_groups_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_attribute_groups_test.js: %v\n%s", err, out)
	}
}

func TestProductAttributeGroups_ProductFormWiring(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	modPos := strings.Index(string(index), `src="/admin/product_attribute_groups.js"`)
	adminPos := strings.Index(string(index), `src="/admin/admin.js"`)
	if modPos < 0 || modPos > adminPos {
		t.Fatal("index.html must load product_attribute_groups.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	if !strings.Contains(body, "html += renderProductSchemaFields(schema.fields, product, translations, !!productID);") {
		t.Fatal("product form must render schema fields through renderProductSchemaFields")
	}
	start := strings.Index(body, "function renderSchemaField(")
	if start < 0 {
		t.Fatal("admin.js must define renderSchemaField")
	}
	end := strings.Index(body[start:], "\n    function ")
	if !strings.Contains(body[start:start+end], "productAttributeSelectNeedsEmptyOption(field)") {
		t.Fatal("renderSchemaField must offer an empty option on optional attribute selects")
	}
}
