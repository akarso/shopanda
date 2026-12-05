package admin_test

import (
	"strings"
	"testing"
)

// PR-1319: order detail in two columns with grouped panels; uniform stat tiles.
func TestAdminOrderDetail_TwoColumnsAndTotals(t *testing.T) {
	js := serveAdminAsset(t, "/admin/admin.js")
	for _, needle := range []string{
		`'<div class="order-detail">'`,
		`'<div class="order-detail-main">'`,
		`'<div class="order-detail-side">'`,
		`<dl class="order-totals">`,
		`totalRow('Total', formatMoney(orderGrandTotal(order), order.currency), 'order-total')`,
		`<h3>Payment & Refund</h3><div id="order-refund-panel"></div>`,
		`<h3>Shipping</h3><div id="order-shipment-panel">`,
		`title.textContent = "Order " + shortRef(order.id);`,
		"function formatDateTime(value)",
		`"<dt>Method</dt><dd>" + esc(sh.method || "") + "</dd>"`,
		"pageHeader('Dashboard')",
	} {
		if !strings.Contains(js, needle) {
			t.Errorf("admin.js missing %q", needle)
		}
	}
	if strings.Contains(js, "<p><strong>Order ID:</strong>") || strings.Contains(js, "<p><strong>Subtotal:</strong>") {
		t.Error("order detail still renders Label: value paragraphs")
	}

	css := serveAdminAsset(t, "/admin/admin.css")
	for _, needle := range []string{
		"grid-template-columns: minmax(0, 1fr) 20rem;",
		".order-totals .order-total {",
		".admin-dl {",
		"grid-template-columns: repeat(4, minmax(0, 1fr));",
		".stat-card p {\n    margin: var(--space-2) 0 0;\n    font-size: 1.5rem;",
	} {
		if !strings.Contains(css, needle) {
			t.Errorf("admin.css missing %q", needle)
		}
	}
	if strings.Contains(css, "1.4fr 1.4fr 1fr 1fr") {
		t.Error("stat tiles still use uneven widths")
	}
}
