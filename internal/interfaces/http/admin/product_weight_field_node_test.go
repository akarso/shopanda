package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1992: weight on the product form and variant rows.
func TestProductWeightField_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product weight field tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_weight_field_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_weight_field_test.js: %v\n%s", err, out)
	}
}

func TestProductWeightField_ProductFormWiring(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	modPos := strings.Index(string(index), `src="/admin/product_weight_field.js"`)
	adminPos := strings.Index(string(index), `src="/admin/admin.js"`)
	if modPos < 0 || modPos > adminPos {
		t.Fatal("index.html must load product_weight_field.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	section := func(name string) string {
		start := strings.Index(body, "function "+name+"(")
		if start < 0 {
			t.Fatalf("admin.js must define %s", name)
		}
		end := strings.Index(body[start:], "\n    function ")
		return body[start : start+end]
	}
	if !strings.Contains(section("renderProductSchemaFields"), "productWeightSectionHTML(product)") {
		t.Fatal("product form must render the weight section (in Shipping since PR-2156)")
	}
	if !strings.Contains(section("collectProductPayload"), "appendProductWeightPayload(form, payload)") {
		t.Fatal("collectProductPayload must send has_weight and weight")
	}
	variants := section("renderVariants")
	if !strings.Contains(variants, "productWeightVariantCell(v.weightGrams)") || !strings.Contains(variants, "payload.weight = weightEntryToKgText(weightRaw)") {
		t.Fatal("variant rows must edit the weight in the shop unit and send it as kg text")
	}
	if !strings.Contains(body, "bindProductWeightField(form);") {
		t.Fatal("product form must bind the weight field")
	}
}
