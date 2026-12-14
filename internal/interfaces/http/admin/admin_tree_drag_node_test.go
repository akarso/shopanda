package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1977: drag-and-drop tree moves for the menu (and category) editors.
func TestAdminTreeDrag_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin tree drag tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "admin_tree_drag_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test admin_tree_drag_test.js: %v\n%s", err, out)
	}
}

func TestAdminShell_LoadsTreeDragBeforeAdminJS(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	dragPos := strings.Index(html, `src="/admin/admin_tree_drag.js"`)
	adminPos := strings.Index(html, `src="/admin/admin.js"`)
	if dragPos < 0 || adminPos < 0 || dragPos > adminPos {
		t.Fatal("index.html must load admin_tree_drag.js before admin.js")
	}
	js := serveAdminAsset(t, "/admin/admin_tree_drag.js")
	if !strings.Contains(js, "root.ShopandaTreeDrag = api;") {
		t.Fatal("admin_tree_drag.js is not served")
	}
}
