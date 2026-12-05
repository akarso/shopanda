package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAdminNav_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin nav tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "admin_nav_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test admin_nav_test.js: %v\n%s", err, out)
	}
}

// D11/D12 (PR-1317): one scope button, collapsible groups, collapse control.
func TestAdminShell_ScopeButtonAndCollapsibleSidebar(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	for _, needle := range []string{
		`id="admin-scope-toggle" aria-expanded="false" aria-controls="admin-scope-panel"`,
		`id="admin-scope-panel" role="group" aria-label="Admin scope context" hidden`,
		`id="admin-nav-collapse" aria-controls="admin-sidebar" aria-expanded="true"`,
		`data-nav-group="sales"`,
		`aria-controls="nav-group-sales"`,
		`<ul id="nav-group-sales">`,
		`<span class="nav-label">Orders</span>`,
		`id="admin-nav-tip" aria-hidden="true" hidden`,
	} {
		if !strings.Contains(html, needle) {
			t.Errorf("index.html missing %q", needle)
		}
	}
	navPos := strings.Index(html, `src="/admin/admin_nav.js"`)
	adminPos := strings.Index(html, `src="/admin/admin.js"`)
	if navPos < 0 || adminPos < 0 || navPos > adminPos {
		t.Error("index.html must load admin_nav.js before admin.js")
	}
	if got := strings.Count(html, `class="nav-group-toggle"`); got != 10 {
		t.Errorf("nav group toggles = %d, want 10", got)
	}

	css := serveAdminAsset(t, "/admin/admin.css")
	for _, needle := range []string{
		"--admin-header-height: 48px;",
		"--admin-rail-width: 56px;",
		"--border-subtle: #d5dbe1;",
		"--border-subtle: #2a3340;",
		`.admin-layout[data-sidebar="rail"] .admin-sidebar {`,
		`.admin-layout:not([data-sidebar="rail"]) .nav-group[data-collapsed] > ul {`,
		"background: var(--surface-raised);\n    color: var(--text);\n    border-bottom: 1px solid var(--border-subtle);",
	} {
		if !strings.Contains(css, needle) {
			t.Errorf("admin.css missing %q", needle)
		}
	}

	icons := serveAdminAsset(t, "/admin/icons.svg")
	for _, id := range []string{"chevron-down", "panel-left-close", "panel-left-open"} {
		if !strings.Contains(icons, `<symbol id="`+id+`"`) {
			t.Errorf("icons.svg missing %s", id)
		}
	}
}
