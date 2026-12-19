package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1990: extra product images for the storefront gallery.
func TestProductGalleryField_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product gallery field tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_gallery_field_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_gallery_field_test.js: %v\n%s", err, out)
	}
}

func TestProductGalleryField_ProductFormWiring(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	fieldPos := strings.Index(string(index), `src="/admin/product_gallery_field.js"`)
	adminPos := strings.Index(string(index), `src="/admin/admin.js"`)
	if fieldPos < 0 || fieldPos > adminPos {
		t.Fatal("index.html must load product_gallery_field.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	start := strings.Index(body, "function collectProductPayload(")
	if start < 0 {
		t.Fatal("admin.js must define collectProductPayload")
	}
	end := strings.Index(body[start:], "\n    function ")
	collect := body[start : start+end]
	if !strings.Contains(collect, "appendProductGalleryPayload(form, payload)") {
		t.Fatal("collectProductPayload must send the gallery images")
	}
	for _, needle := range []string{"media: renderProductMediaField(product) + renderProductGalleryField(product)", "setupProductGalleryField(form, product);"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("product form must call %q", needle)
		}
	}
}
