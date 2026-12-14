package admin_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestBackInStockAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for back-in-stock admin UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "back_in_stock_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test back_in_stock_admin_ui_test.js: %v\n%s", err, out)
	}
}
