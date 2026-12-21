package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-2154: the menu editor's category rules.
func TestMenuNesting_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for menu nesting tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "menu_nesting_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test menu_nesting_test.js: %v\n%s", err, out)
	}
}

// The editor loads the rules and uses them for the checkbox, every move and
// Save; the hint escapes its text.
func TestMenuEditor_UsesNestingRules(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	nesting, adminJS := strings.Index(html, `src="/admin/menu_nesting.js"`), strings.Index(html, `src="/admin/admin.js"`)
	if nesting < 0 || adminJS < 0 || nesting > adminJS {
		t.Fatal("index.html must load menu_nesting.js before admin.js")
	}
	if !strings.Contains(serveAdminAsset(t, "/admin/menu_nesting.js"), "root.ShopandaMenuNesting = api;") {
		t.Fatal("menu_nesting.js is not served")
	}
	src := readAdminDist(t, "admin.js")
	for _, want := range []string{
		"if (window.ShopandaMenuNesting.canShowTree(item)) {\n                html += menuCategoryTreeControl(item, menuItemHasChildren(ordered, itemID));",
		`var locked = nested && !treeOn;`,
		`(locked ? " disabled" : "")`,
		`'<p class="admin-form-hint">' + esc(what + rule) + '</p>'`,
		"if (nested && treeOn) {",
		"var refused = window.ShopandaMenuNesting.moveError(next, id);",
		"if (refused) {\n                var status = editorRoot.querySelector(\"#menu-add-status\");",
		"status.textContent = refused;\n                }\n                return;\n            }\n            rerender(next, statusText);",
		"var nestingProblem = window.ShopandaMenuNesting.nestingError(payload.items);",
		"if (nestingProblem) {\n                    msg.innerHTML = '<p role=\"alert\">' + esc(nestingProblem) + \"</p>\";\n                    return;\n                }",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("admin.js missing %q", want)
		}
	}
	apply := src[strings.Index(src, "function apply(next, id, statusText, focusMove) {"):]
	if strings.Index(apply, "moveError(next, id)") > strings.Index(apply, "rerender(next, statusText);") {
		t.Error("a move must be checked before it is applied")
	}
	if strings.Contains(src, `if (linkType === "category") {
                html += '<label class="menu-item-active"><input type="checkbox" name="show_category_tree"`) {
		t.Error("the tree checkbox is for category links and the Categories link alike")
	}
}
