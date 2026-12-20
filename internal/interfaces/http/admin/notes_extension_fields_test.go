package admin_test

import (
	"os"
	"strings"
	"testing"
)

// PR-1906e: block notes keep a gap to what follows; inline, last-child and
// grid-form notes do not.
func TestAdminScopeNoteSpacing(t *testing.T) {
	css, err := os.ReadFile("dist/admin.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	for _, want := range []string{
		// PR-2153: every hint class, not only settings-scope-note.
		"p:is(.settings-scope-note, .admin-form-hint, .hint),\ndiv.settings-scope-note {\n    margin-bottom: var(--space-3);",
		"p:is(.settings-scope-note, .admin-form-hint, .hint):last-child,\ndiv.settings-scope-note:last-child,",
		"td :is(.settings-scope-note, .admin-form-hint, .hint),",
		":is(.admin-form, .admin-form > fieldset, .admin-form-section, .admin-form-section > fieldset, .admin-form-fields, .admin-form-fields > fieldset, .admin-field) > :is(.settings-scope-note, .admin-form-hint, .hint) {",
		"> :is(.settings-scope-note, .admin-form-hint, .hint) {\n    margin-bottom: 0;",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("admin.css lacks %q", want)
		}
	}
	for _, inline := range []string{"span.settings-scope-note", "small.admin-form-hint", "span.admin-form-hint", "span.hint"} {
		if strings.Contains(s, inline) {
			t.Errorf("inline notes (%s) must keep no margin", inline)
		}
	}
}

// PR-1906e: Extension Fields says what it is for and explains its choices.
func TestAdminExtensionFieldsExplainsItself(t *testing.T) {
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	for _, want := range []string{
		"Extension fields add your own fields where the shop has none",
		`adminScreenLink("/admin/products")`,
		"EXTENSION_FIELD_HINTS.type", "EXTENSION_FIELD_HINTS.scope",
		"EXTENSION_FIELD_HINTS.visibility", "EXTENSION_FIELD_HINTS.storage",
		"Snapshot: for cart items, the value is copied onto the order line when the order is placed",
		"Computed: a plugin works it out when needed and nothing is saved",
		"Private: only the admin and plugins see it",
		`{ value: "enum", label: "List of options" }`,
		`{ value: "pdp", label: "Product page (computed)" }`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("admin.js lacks %q", want)
		}
	}
	for _, gone := range []string{"Define custom field schemas", "Enum options (comma-separated)", "PDP (computed)"} {
		if strings.Contains(s, gone) {
			t.Errorf("admin.js still has %q", gone)
		}
	}
}
