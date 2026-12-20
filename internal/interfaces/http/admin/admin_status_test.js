const { test } = require("node:test");
const assert = require("node:assert/strict");
const status = require("./dist/admin_status.js");

const cases = {
    warning: ["pending", "draft", "low stock", "low-stock", "inactive", "on hold", "refunded", "expired"],
    accent: ["confirmed", "processing", "running", "queued", "issued"],
    success: ["paid", "done", "completed", "shipped", "delivered", "success", "active", "approved", "in stock", "enabled", "redeemed", "assigned", "live"],
    danger: ["cancelled", "canceled", "failed", "rejected", "out of stock", "disabled", "void", "revoked", "exhausted", "error"],
    muted: ["", null, "unknown", "approximate", "unassigned"]
};

test("statusTone matches the list decision table", () => {
    for (const [tone, keys] of Object.entries(cases)) {
        for (const key of keys) {
            assert.equal(status.statusTone(key), tone, key);
        }
    }
});

test("statusBadge uses the tone class, keeps a label override, and treats empty as unknown", () => {
    assert.match(status.statusBadge("low stock"), /class="badge badge-warning"/);
    assert.match(status.statusBadge("low stock"), />low stock</);
    assert.doesNotMatch(status.statusBadge("pending"), /badge-pending/);
    assert.match(status.statusBadge("canceled"), /badge-danger/);
    assert.match(status.statusBadge("cancelled"), /badge-danger/);
    const labeled = status.statusBadge("active", "yes");
    assert.match(labeled, /badge-success/);
    assert.match(labeled, />yes</);
    assert.match(status.statusBadge(""), />unknown</);
    assert.match(status.statusBadge(null), /badge-muted/);
});

test("emptyStateCell escapes the message", () => {
    const html = status.emptyStateCell(3, "<b>");
    assert.match(html, /class="empty-state"/);
    assert.match(html, /colspan="3"/);
    assert.match(html, /&lt;b&gt;/);
    assert.doesNotMatch(html, /<b>/);
});
