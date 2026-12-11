package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1968: every admin password field gets a show/hide button.
func TestAdminPasswordToggle_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin password toggle tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "admin_password_toggle_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test admin_password_toggle_test.js: %v\n%s", err, out)
	}
}

func TestAdminPasswordToggle_IndexLoadsScript(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), `<script src="/admin/admin_password_toggle.js"></script>`) {
		t.Fatal("index.html must load admin_password_toggle.js")
	}
	css, err := os.ReadFile("dist/admin.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".password-toggle") {
		t.Fatal("admin.css must style .password-toggle")
	}
}
