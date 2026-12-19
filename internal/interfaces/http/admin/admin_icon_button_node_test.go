package admin_test

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// PR-2159: one icon button for the whole admin.
func TestAdminIconButton_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin icon button tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "admin_icon_button_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test admin_icon_button_test.js: %v\n%s", err, out)
	}
}

func TestAdminShell_LoadsIconButtonBeforeItsUsers(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	icons := strings.Index(html, `src="/admin/admin_icon_button.js"`)
	if icons < 0 {
		t.Fatal("index.html must load admin_icon_button.js")
	}
	for _, user := range []string{"admin_tree_drag.js", "attribute_options_editor.js", "admin.js"} {
		at := strings.Index(html, `src="/admin/`+user+`"`)
		if at < 0 || at < icons {
			t.Errorf("index.html must load admin_icon_button.js before %s", user)
		}
	}
	if !strings.Contains(serveAdminAsset(t, "/admin/admin_icon_button.js"), "root.ShopandaAdminIcons = api;") {
		t.Fatal("admin_icon_button.js is not served")
	}
}

// The icon button is square at the control height (36px; 28px in tables),
// beats the text button size rule, and neighbours in a group keep a gap.
// Text arrows are gone from the reorder buttons.
func TestAdminIconButton_SquareWithGap(t *testing.T) {
	css := readAdminDist(t, "admin.css")
	if !strings.Contains(css, "\n.admin-icon-button,\n.admin-content .admin-icon-button {") {
		t.Fatal("the icon button rule must also name .admin-content so it beats the text button min-height")
	}
	rule := cssRuleBody(t, css, ".admin-content .admin-icon-button")
	for _, want := range []string{
		"--admin-icon-button-size: var(--admin-control-height);",
		"\n    width: var(--admin-icon-button-size);",
		"\n    height: var(--admin-icon-button-size);",
		"min-width: var(--admin-icon-button-size);",
		"min-height: var(--admin-icon-button-size);",
		"padding: 0;",
		"flex: none;",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".admin-icon-button missing %q", want)
		}
	}
	tableAt := strings.Index(css, "\n.admin-table .admin-icon-button {")
	if tableAt < 0 || tableAt < strings.Index(css, "\n.admin-icon-button,\n") {
		t.Error("the table size must come after the base icon button rule")
	} else if !strings.Contains(cssRuleBody(t, css, ".admin-table .admin-icon-button"), "--admin-icon-button-size: var(--admin-control-height-sm);") {
		t.Error("icon buttons in tables use the small control height")
	}
	if !strings.Contains(cssRuleBody(t, css, ".admin-icon-button:not(.admin-button-danger)"), "border: 1px solid var(--border);") {
		t.Error("the plain icon button is outlined")
	}
	group := cssRuleBody(t, css, ".admin-icon-group")
	for _, want := range []string{"display: inline-flex;", "gap: var(--space-2);"} {
		if !strings.Contains(group, want) {
			t.Errorf(".admin-icon-group missing %q", want)
		}
	}
	if !strings.Contains(cssRuleBody(t, css, ".product-relations__list .admin-icon-group"), "margin-inline: var(--space-1);") {
		t.Error("related product move buttons keep a gap to the name and to Remove")
	}
	if !strings.Contains(cssRuleBody(t, css, ".product-documents__actions"), "gap: var(--space-2);") {
		t.Error("document actions keep the icon group gap")
	}
	// Menu and category rows group their moves; names reach moveButtons as
	// plain text (the button escapes them once).
	adminJS := readAdminDist(t, "admin.js")
	for _, want := range []string{
		"window.ShopandaAdminIcons.group(window.ShopandaTreeDrag.moveButtons(moves, itemName))",
		"window.ShopandaAdminIcons.group(orderingControls + deleteControl)",
		"'category ' + categoryName)",
	} {
		if !strings.Contains(adminJS, want) {
			t.Errorf("admin.js missing %q", want)
		}
	}
	if regexp.MustCompile(`moveButtons\([^;]*(categoryLabel|, name\))`).MatchString(adminJS) {
		t.Error("moveButtons gets an HTML-escaped name; pass the plain name")
	}
	if strings.Contains(css, ".tree-move-btn") {
		t.Error(".tree-move-btn is replaced by the plain icon button")
	}
	for _, f := range []string{"product_relations_section.js", "product_documents_section.js", "attribute_options_editor.js", "admin_tree_drag.js"} {
		src := readAdminDist(t, f)
		for _, arrow := range []string{"↑</button>", "↓</button>", "×</button>", "&uarr;", "&darr;", "tree-move-btn"} {
			if strings.Contains(src, arrow) {
				t.Errorf("%s still has %q; use ShopandaAdminIcons.button", f, arrow)
			}
		}
	}
}
