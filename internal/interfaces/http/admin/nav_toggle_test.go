package admin_test

import (
	"strings"
	"testing"
)

// PR-1908: the admin's mobile menu button is the hamburger alone. Its
// "Menu" label stays in the button, visually hidden, as its accessible name;
// the hit area is at least 44px.
func TestAdminNavToggle_IconOnly(t *testing.T) {
	page := readAdminDist(t, "index.html")
	start := strings.Index(page, `<button type="button" class="admin-nav-toggle" id="admin-nav-toggle"`)
	if start < 0 {
		t.Fatal("admin nav toggle not found")
	}
	button := page[start : start+strings.Index(page[start:], "</button>")]
	if !strings.Contains(button, `<span class="admin-nav-toggle-label">Menu</span>`) {
		t.Fatalf("toggle must keep its Menu label: %s", button)
	}
	if !strings.Contains(button, `aria-hidden="true"><use href="/admin/icons.svg#menu">`) {
		t.Fatalf("toggle must show the hamburger icon: %s", button)
	}
	if strings.Contains(button, "aria-label") {
		t.Fatal("the hidden label names the button; no aria-label to drift from it")
	}

	css := readAdminDist(t, "admin.css")
	hidden := cssRuleBody(t, css, ".admin-nav-toggle-label,\n.admin-layout[data-sidebar=\"rail\"] .nav-label")
	for _, want := range []string{"position: absolute;", "width: 1px;", "clip: rect(0, 0, 0, 0);"} {
		if !strings.Contains(hidden, want) {
			t.Errorf("toggle label must be visually hidden: missing %q", want)
		}
	}
	toggle := cssRuleBody(t, css, ".admin-nav-toggle")
	for _, want := range []string{"min-width: 2.75rem;", "min-height: 2.75rem;"} {
		if !strings.Contains(toggle, want) {
			t.Errorf(".admin-nav-toggle missing %q (44px hit area)", want)
		}
	}
}
