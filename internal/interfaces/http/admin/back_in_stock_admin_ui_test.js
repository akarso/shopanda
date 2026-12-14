"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const ui = require("./dist/back_in_stock_admin_ui.js");

test("listURL asks one row more than a page and carries the filters", () => {
    assert.equal(ui.listURL({}, 0, 20), "/admin/back-in-stock?offset=0&limit=21");
    assert.equal(
        ui.listURL({ status: "confirmed", email: " Ala+x@Example.test " }, 40, 20),
        "/admin/back-in-stock?offset=40&limit=21&status=confirmed&email=ala%2Bx%40example.test"
    );
});

test("exportURL carries the same filters, no paging", () => {
    assert.equal(ui.exportURL({}), "/admin/back-in-stock/export");
    assert.equal(ui.exportURL({ status: "pending", email: "a@b.test" }), "/admin/back-in-stock/export?status=pending&email=a%40b.test");
});

test("filtersHTML keeps the chosen status and address", () => {
    const html = ui.filtersHTML({ status: "notified", email: "a@b.test" });
    assert.match(html, /<option value="notified" selected>/);
    assert.match(html, /<option value="">All statuses<\/option>/);
    assert.match(html, /name="email"[^>]*value="a@b.test"/);
    assert.match(html, /data-bis-export/);
    assert.doesNotMatch(html, /\son[a-z]+=/, "no inline handlers (CSP)");
});

const sample = (over) => Object.assign({
    id: "s1", email: "ala@example.test", customer_id: "", status: "confirmed",
    product_id: "p1", product_name: "<b>Boot</b>", product_slug: "boot",
    created_at: "2026-12-01T10:00:00Z", confirmed_at: "2026-12-01T10:05:00Z", notified_at: null, unsubscribed_at: null
}, over || {});

test("rowsHTML escapes, links the product and an account, and shows the last step", () => {
    const fmt = (s) => "D(" + s + ")";
    const html = ui.rowsHTML([sample(), sample({ id: "s2", customer_id: "c9", status: "notified", notified_at: "2026-12-03T08:00:00Z" })], fmt);
    assert.match(html, /&lt;b&gt;Boot&lt;\/b&gt;/);
    assert.match(html, /href="\/admin\/products\/p1" data-link/);
    assert.match(html, /href="\/admin\/customers\/c9" data-link>account</);
    assert.match(html, /D\(2026-12-01T10:00:00Z\)/);
    assert.match(html, /notified D\(2026-12-03T08:00:00Z\)/);
    assert.match(html, /confirmed D\(2026-12-01T10:05:00Z\)/);
    assert.match(ui.rowsHTML([], fmt), /No sign-ups match\./);
});

test("pageSlice and pagerHTML", () => {
    const rows = Array.from({ length: 21 }, (_, i) => sample({ id: "s" + i }));
    const page = ui.pageSlice(rows, 20);
    assert.equal(page.rows.length, 20);
    assert.equal(page.hasNext, true);
    const pager = ui.pagerHTML(20, 20, 5, false);
    assert.match(pager, /Sign-ups 21–25/);
    assert.match(pager, /data-bis-page="next"[^>]*disabled/);
    assert.doesNotMatch(pager, /data-bis-page="prev"[^>]*disabled/);
});

test("index.html loads the module before admin.js and lists the page under Customers", () => {
    const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
    const modPos = index.indexOf('src="/admin/back_in_stock_admin_ui.js"');
    assert.ok(modPos > 0 && modPos < index.indexOf('src="/admin/admin.js"'));
    const group = index.slice(index.indexOf('id="nav-group-customers"'), index.indexOf('data-nav-group="marketing"'));
    assert.match(group, /href="\/admin\/customers\/back-in-stock" data-link/);
    const admin = fs.readFileSync(path.join(__dirname, "dist", "admin.js"), "utf8");
    assert.match(admin, /"\/admin\/customers\/back-in-stock": \{ title: "Back-in-stock sign-ups", render: renderBackInStockPage, auth: true \}/);
});
