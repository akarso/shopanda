package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1991: size choice for attached images.
func TestMediaSizeChoice_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for media size choice tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "media_size_choice_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test media_size_choice_test.js: %v\n%s", err, out)
	}
}

func adminFunction(t *testing.T, body, name string) string {
	t.Helper()
	start := strings.Index(body, "function "+name+"(")
	if start < 0 {
		t.Fatalf("admin.js must define %s", name)
	}
	end := strings.Index(body[start:], "\n    function ")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end]
}

func TestMediaSizeChoice_Wiring(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	pos := strings.Index(string(index), `src="/admin/media_size_choice.js"`)
	if pos < 0 || pos > strings.Index(string(index), `src="/admin/admin.js"`) {
		t.Fatal("index.html must load media_size_choice.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	checks := map[string][]string{
		"renderProductMediaField":     {`renderMediaSizeField("product-image-size"`},
		"setupProductMediaPicker":     {`refreshMediaSizeField("product-image-size", asset)`, `resetMediaSizeField("product-image-size")`},
		"collectProductPayload":       {"payload.attributes.image_size = mediaSizeFieldValue(form)"},
		"renderCategoryImageField":    {`renderMediaSizeField("category-image-size"`},
		"setupCategoryImagePicker":    {`refreshMediaSizeField("category-image-size", asset)`},
		"applyCategoryImageMeta":      {"meta.image_size = size", "delete meta.image_size"},
		"formatCategoryMeta":          {`key === "image_size"`},
		"renderBlockConfigFields":     {"renderHeroImagePickerFields(config)"},
		"readBlockConfigFromForm":     {"image_asset_id:", "image_size: mediaSizeFieldValue(form)"},
		"syncBlockConfigFields":       {"setupHeroImagePicker(form)"},
		"renderHeroImagePickerFields": {`name="image_asset_id"`, `renderMediaSizeField("hero-image-size"`},
	}
	for fn, needles := range checks {
		code := adminFunction(t, body, fn)
		for _, needle := range needles {
			if !strings.Contains(code, needle) {
				t.Errorf("%s must contain %q", fn, needle)
			}
		}
	}
}
