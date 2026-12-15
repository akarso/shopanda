package storefront_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// PR-2236: the theme's t() helper for storefront scripts.
func TestStorefrontScriptI18n_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "storefront_i18n_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test storefront_i18n_test.js: %v\n%s", err, out)
	}
}
