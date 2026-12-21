package admin_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// PR-1957b: enum option labels in the admin order view.
func TestOrderExtensionValueText_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin order view tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "order_extension_value_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test order_extension_value_test.js: %v\n%s", err, out)
	}
}
