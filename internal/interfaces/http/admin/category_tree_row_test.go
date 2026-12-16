package admin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PR-1905: a category row starts with a bold Edit link, moves are arrow
// buttons, Delete is a small red × button; every icon is in the sprite and
// every icon button keeps a hit area of at least 24px.
func TestCategoryTreeRow_CompactControls(t *testing.T) {
	src := readAdminDist(t, "admin.js")
	start := strings.Index(src, "function renderCategoryTreeNodes(")
	if start < 0 {
		t.Fatal("renderCategoryTreeNodes not found")
	}
	end := strings.Index(src[start:], "\n    function ")
	body := src[start : start+end]

	order := []string{"data-tree-handle", `class="category-row-edit"`, "<strong>", "orderingControls +", "data-category-delete", "reindexControl +"}
	at := -1
	for _, needle := range order {
		i := strings.Index(body, needle)
		if i < 0 {
			t.Fatalf("category row missing %q", needle)
		}
		if i < at {
			t.Fatalf("category row: %q is out of order; want %v", needle, order)
		}
		at = i
	}
	if !strings.Contains(body, `data-link aria-label="Edit category ' + categoryLabel + '">Edit</a>`) {
		t.Error("Edit link must name the category for screen readers")
	}
	for _, want := range []string{
		`class="admin-button-danger admin-icon-button" aria-label="Delete category ' + categoryLabel + '" title="Delete category ' + categoryLabel + '"`,
		`'">' + treeIconSVG('x') + '</button>'`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Delete must be the red × icon button: missing %q", want)
		}
	}
	if strings.Contains(body, ">Delete</button>") {
		t.Error("Delete must not be a full-size text button")
	}

	icons := readAdminDist(t, "icons.svg")
	for _, id := range []string{"arrow-up", "arrow-down", "arrow-right", "arrow-left", "x"} {
		if !strings.Contains(icons, `<symbol id="`+id+`"`) {
			t.Errorf("icons.svg missing %s", id)
		}
	}

	css := readAdminDist(t, "admin.css")
	rule := cssRuleBody(t, css, ".admin-icon-button")
	for _, want := range []string{"min-width: 1.75rem;", "min-height: 1.75rem;", "width: auto;"} {
		if !strings.Contains(rule, want) {
			t.Errorf(".admin-icon-button missing %q", want)
		}
	}
	if !strings.Contains(cssRuleBody(t, css, ".admin-icon-button:focus-visible"), "outline: 2px solid var(--focus-ring);") {
		t.Error("icon buttons need a visible focus ring")
	}
	if !strings.Contains(cssRuleBody(t, css, ".category-row-edit"), "font-weight: 600;") {
		t.Error("Edit link must be bolder than the row")
	}
}

func readAdminDist(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("dist", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func cssRuleBody(t *testing.T, css, sel string) string {
	t.Helper()
	at := strings.Index(css, "\n"+sel+" {")
	if at < 0 {
		t.Fatalf("admin.css missing %s", sel)
	}
	end := strings.Index(css[at:], "}")
	return css[at : at+end]
}
