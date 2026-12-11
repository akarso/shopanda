package storefront_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// PR-1990: zoom, swipe, and thumbnail logic of js/pdp-gallery.js.
func TestStorefrontPDPGallery_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "pdp_gallery_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test pdp_gallery_test.js: %v\n%s", err, out)
	}
}
