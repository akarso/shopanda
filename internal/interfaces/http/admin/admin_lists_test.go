package admin_test

import (
	"strings"
	"testing"
)

// PR-1318: list tables share short ids, a Guest marker, and local dates.
func TestAdminLists_ShortRefsGuestAndDates(t *testing.T) {
	js := serveAdminAsset(t, "/admin/admin.js")
	for _, needle := range []string{
		"function shortRef(id)",
		`return "#" + raw.split("-")[0].slice(0, 8);`,
		"function refCell(id, href)",
		`if (!customerID) return '<td class="admin-muted">Guest</td>';`,
		`toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" })`,
		`refCell(o.id, "/admin/orders/" + encodeURIComponent(o.id)) +`,
		"customerCell(o.customer_id) +",
		"customerCell(customerID) +",
		`refCell(idRaw, idRaw ? "/admin/products/" + encodeURIComponent(idRaw) : "")`,
		`<label>Status<select id="orders-status-filter">`,
	} {
		if !strings.Contains(js, needle) {
			t.Errorf("admin.js missing %q", needle)
		}
	}
	// Only formatDate may cut a timestamp to its date part.
	if n := strings.Count(js, "substring(0, 10)"); n != 1 {
		t.Errorf("substring(0, 10) appears %d times, want 1 (the formatDate fallback)", n)
	}

	css := serveAdminAsset(t, "/admin/admin.css")
	for _, needle := range []string{
		".admin-ref {",
		".admin-muted {",
		".admin-content :has(> .admin-table) {\n        overflow-x: auto;",
		"border: 1px solid var(--border-subtle);\n    border-radius: var(--radius-surface);",
	} {
		if !strings.Contains(css, needle) {
			t.Errorf("admin.css missing %q", needle)
		}
	}
}
