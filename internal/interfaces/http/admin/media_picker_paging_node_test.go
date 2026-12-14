package admin_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestMediaPickerPaging_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for media picker paging tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "media_picker_paging_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test media_picker_paging_test.js: %v\n%s", err, out)
	}
}
