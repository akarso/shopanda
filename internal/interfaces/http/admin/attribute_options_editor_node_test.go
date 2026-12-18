package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1948b: attribute option rows editor.
func TestAttributeOptionsEditor_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for attribute options editor tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "attribute_options_editor_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test attribute_options_editor_test.js: %v\n%s", err, out)
	}
}

func TestAdminShell_LoadsAttributeOptionsEditorBeforeAdminJS(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	editorPos := strings.Index(html, `src="/admin/attribute_options_editor.js"`)
	adminPos := strings.Index(html, `src="/admin/admin.js"`)
	if editorPos < 0 || adminPos < 0 || editorPos > adminPos {
		t.Fatal("index.html must load attribute_options_editor.js before admin.js")
	}
	if js := serveAdminAsset(t, "/admin/attribute_options_editor.js"); !strings.Contains(js, "root.ShopandaAttributeOptions = api;") {
		t.Fatal("attribute_options_editor.js is not served")
	}
	if icons := serveAdminAsset(t, "/admin/icons.svg"); !strings.Contains(icons, `<symbol id="plus"`) {
		t.Fatal("icons.svg has no plus icon")
	}
	admin := serveAdminAsset(t, "/admin/admin.js")
	for _, want := range []string{"ShopandaAttributeOptions.mount", "/admin/attribute-languages", "optionsEditor.body()", "data-attribute-options-box"} {
		if !strings.Contains(admin, want) {
			t.Fatalf("admin.js must wire the option rows editor: missing %q", want)
		}
	}
	if strings.Contains(admin, `name="options"`) {
		t.Fatal("the comma options input is still there")
	}
}

// PR-1957: the extension field form uses the same editor for enum options.
func TestAdminJS_ExtensionFieldFormUsesOptionRows(t *testing.T) {
	admin := serveAdminAsset(t, "/admin/admin.js")
	for _, want := range []string{
		"/admin/extensions/option-languages",
		"data-extension-options-box",
		"ShopandaAttributeOptions.optionsFromEnum(field && field.validation)",
		"ShopandaAttributeOptions.enumFromOptions(options)",
		"option_labels: built.option_labels",
		"optLabels[opt].label",
	} {
		if !strings.Contains(admin, want) {
			t.Fatalf("admin.js extension field form: missing %q", want)
		}
	}
	for _, gone := range []string{"parseExtensionFieldOptions", "Options for a list, comma-separated"} {
		if strings.Contains(admin, gone) {
			t.Fatalf("admin.js still has %q", gone)
		}
	}
}
