package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1962c2: PDF documents editor on the product form.
func TestProductDocumentsSection_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product documents UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_documents_section_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_documents_section_test.js: %v\n%s", err, out)
	}
}

func TestProductDocumentsSection_Wired(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(index), `<script src="/admin/product_documents_section.js"></script>`)
	j := strings.Index(string(index), `<script src="/admin/admin.js"`)
	if i < 0 || j < 0 || i > j {
		t.Fatal("index.html must load product_documents_section.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"setupProductDocumentsSection(typeSectionsHost, productID);",
		"ShopandaProductDocumentsSection",
		"languages: sectionAPI.storeLanguages(adminScopeStores),",
		`openMediaPicker(done, { kind: "pdf" });`,
		"Save the product to add PDF documents.",
	} {
		if !strings.Contains(string(js), want) {
			t.Fatalf("admin.js missing %q", want)
		}
	}
}
