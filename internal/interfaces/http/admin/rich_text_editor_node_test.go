package admin_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1960c: rich text editor for the page body and the rich text block body.
func TestRichTextEditor_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for rich text editor tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "rich_text_editor_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test rich_text_editor_test.js: %v\n%s", err, out)
	}
}

// The vendored engine is served from the binary with its licence, and its
// checksum is the one the vendor README records.
func TestRichTextEditor_VendoredSquire(t *testing.T) {
	js := serveAdminAsset(t, "/admin/vendor/squire.js")
	if !strings.Contains(js, "window.Squire=") {
		t.Fatal("vendor/squire.js is not the Squire build")
	}
	sum := sha256.Sum256([]byte(js))
	readme, err := os.ReadFile("dist/vendor/README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Squire 2.4.11", "squire-rte@2.4.11", hex.EncodeToString(sum[:])} {
		if !strings.Contains(string(readme), want) {
			t.Fatalf("vendor/README.md does not record %q", want)
		}
	}
	licence := serveAdminAsset(t, "/admin/vendor/squire-LICENSE.txt")
	if !strings.Contains(licence, "MIT License") || !strings.Contains(licence, "Neil Jenkins") {
		t.Fatal("vendor/squire-LICENSE.txt is not Squire's MIT licence")
	}
}

// Only the editor's own script loads with the shell; Squire loads when a
// page or rich text block form opens.
func TestRichTextEditor_ShellAndWiring(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	editorPos := strings.Index(html, `src="/admin/rich_text_editor.js"`)
	adminPos := strings.Index(html, `src="/admin/admin.js"`)
	if editorPos < 0 || adminPos < 0 || editorPos > adminPos {
		t.Fatal("index.html must load rich_text_editor.js before admin.js")
	}
	if strings.Contains(html, "squire.js") {
		t.Fatal("index.html must not load squire.js on every screen")
	}
	if js := serveAdminAsset(t, "/admin/rich_text_editor.js"); !strings.Contains(js, "root.ShopandaRichText = api;") {
		t.Fatal("rich_text_editor.js is not served")
	}
	admin := serveAdminAsset(t, "/admin/admin.js")
	for _, want := range []string{
		`ShopandaRichText.load("/admin/vendor/squire.js")`,
		"mountRichTextField(form.elements.content);",
		`if (blockType === "rich_text" && form.elements.body) {`,
		`openMediaPicker(done, { kind: "image" });`,
	} {
		if !strings.Contains(admin, want) {
			t.Fatalf("admin.js must wire the rich text editor: missing %q", want)
		}
	}
	icons := serveAdminAsset(t, "/admin/icons.svg")
	for _, id := range []string{"pilcrow", "heading-2", "heading-3", "bold", "italic", "list", "list-ordered", "text-quote", "link", "image", "remove-formatting", "undo-2", "redo-2", "code-xml"} {
		if !strings.Contains(icons, `<symbol id="`+id+`"`) {
			t.Fatalf("icons.svg has no %s icon", id)
		}
	}
	css := serveAdminAsset(t, "/admin/admin.css")
	for _, want := range []string{".rich-text-toolbar", `.rich-text-button[aria-pressed="true"]`, ".rich-text-content:focus-visible"} {
		if !strings.Contains(css, want) {
			t.Fatalf("admin.css missing %q", want)
		}
	}
}
