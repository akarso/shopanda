package admin_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestProductBatchAttributesUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product batch attributes UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "product_batch_attributes_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_batch_attributes_ui_test.js: %v\n%s", err, out)
	}
}
