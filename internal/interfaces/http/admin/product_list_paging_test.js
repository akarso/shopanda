"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
require("./dist/admin_pager.js");
const paging = require("./dist/product_list_paging.js");

test("pageURL asks for one page and its total (PR-2151b)", () => {
    assert.equal(paging.pageURL(0, 20), "/admin/products?offset=0&limit=20&include_total=1");
    assert.equal(paging.pageURL(40, 20), "/admin/products?offset=40&limit=20&include_total=1");
    assert.equal(paging.pageURL(100, 50), "/admin/products?offset=100&limit=50&include_total=1");
});

test("pageURL adds the weight-missing filter only when it is on", () => {
    assert.equal(paging.pageURL(0, 20, { weightMissing: true }), "/admin/products?offset=0&limit=20&include_total=1&weight_missing=true");
    assert.equal(paging.pageURL(20, 20, { weightMissing: false }), "/admin/products?offset=20&limit=20&include_total=1");
    assert.equal(paging.pageURL(0, 20, null), "/admin/products?offset=0&limit=20&include_total=1");
});

test("filterHTML renders the weight-missing toggle in its current state", () => {
    const off = paging.filterHTML({ weightMissing: false });
    assert.match(off, /<input type="checkbox" data-products-filter="weight_missing">/);
    assert.match(off, /Only products missing a weight/);
    assert.match(paging.filterHTML({ weightMissing: true }), /data-products-filter="weight_missing" checked>/);
    assert.doesNotMatch(off, /\son[a-z]+=/, "no inline handlers (CSP)");
});

test("emptyText names the filter when the filtered list is empty", () => {
    assert.equal(paging.emptyText({ weightMissing: false }), "No products.");
    assert.equal(paging.emptyText({ weightMissing: true }), "Every product that ships by weight has one.");
});

// PR-2151b: Products uses the shared pager (numbered pages, First, Last,
// Per page) with the list total, and its own pager helpers are gone.
test("Products screen pages with the shared pager, the total and Per page", () => {
    assert.equal(paging.pageSlice, undefined);
    assert.equal(paging.pagerHTML, undefined);
    const src = fs.readFileSync(path.join(__dirname, "dist", "admin.js"), "utf8");
    const load = src.slice(src.indexOf("function loadProductsGridPage("), src.indexOf("function canBatchProductAttributes("));
    assert.match(load, /paging\.pageURL\(state\.offset, state\.limit, state\)/);
    assert.match(load, /productsResponse\.data\.total/);
    assert.match(load, /ShopandaProductGridPicker\.pagerHTML\(state, total, "Products", "Product list pages"\)/);
    assert.match(load, /ShopandaProductGridPicker\.goToPage\(state, Infinity, total\)/, "an emptied last page steps back to the new last page");
    const bind = src.slice(src.indexOf("function bindProductsPager("), src.indexOf("function productBatchSelectAllHeader("));
    assert.match(bind, /ShopandaAdminPager\.bind\(pagerBox,/);
    assert.match(bind, /goToPage\(state, page, total\)/);
    assert.match(bind, /setPageSize\(state, size\)/);
    const render = src.slice(src.indexOf("function renderProductsGrid("), src.indexOf("function bindProductsFilters("));
    assert.match(render, /limit: ShopandaProductGridPicker\.PAGE_SIZES\[0\]/);
});

test("selection keeps ids in the order they were picked, across pages", () => {
    const sel = paging.createSelection();
    sel.set("a", true);
    sel.set("b", true);
    sel.set("a", true);
    assert.deepEqual(sel.list(), ["a", "b"]);
    assert.equal(sel.has("b"), true);
    assert.equal(sel.size(), 2);
    sel.set("a", false);
    assert.deepEqual(sel.list(), ["b"]);
    sel.set("", true);
    assert.equal(sel.size(), 1);
    sel.clear();
    assert.equal(sel.size(), 0);
});

test("index.html loads the module before admin.js", () => {
    const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
    const modPos = index.indexOf('src="/admin/product_list_paging.js"');
    const adminPos = index.indexOf('src="/admin/admin.js"');
    assert.ok(modPos > 0, "product_list_paging.js script tag missing");
    assert.ok(modPos < adminPos, "product_list_paging.js must load before admin.js");
});

test("SKU cell: one, several, none and not loaded (PR-1958)", () => {
    const href = "/admin/products/p1";
    assert.equal(paging.skuCellHTML(["MUG-1"], 1, href),
        '<td><a href="/admin/products/p1" data-link><code class="admin-ref">MUG-1</code></a></td>');
    assert.equal(paging.skuCellHTML(["SH-S", "SH-M"], 2, href),
        '<td title="SH-S, SH-M"><a href="/admin/products/p1" data-link><code class="admin-ref">SH-S</code></a> <span class="admin-muted">+1 more</span></td>');
    const capped = paging.skuCellHTML(["A", "B", "C", "D", "E"], 7, href);
    assert.ok(capped.includes('title="A, B, C, D, E, …"'), capped);
    assert.ok(capped.includes("+6 more"), capped);
    assert.equal(paging.skuCellHTML([], 0, href), '<td class="admin-muted">—</td>');
    assert.equal(paging.skuCellHTML(undefined, undefined, href), "<td></td>");
    assert.ok(paging.skuCellHTML(['<b>"x"</b>'], 1, href).includes("&lt;b&gt;&quot;x&quot;&lt;/b&gt;"));
});

test("Stock filter: select, URL and empty text (PR-1983d)", () => {
    const html = paging.filterHTML({});
    assert.match(html, /<select data-products-filter="stock"><option value="" selected>All<\/option><option value="in_stock">In stock<\/option><option value="out">Out of stock<\/option><option value="backorder">On backorder<\/option><option value="untracked">Not tracked<\/option><\/select>/);
    assert.match(paging.filterHTML({ stock: "backorder" }), /<option value="backorder" selected>On backorder/);
    assert.match(paging.filterHTML({ stock: "low" }), /<option value="" selected>All/);
    assert.match(html, /Grouped products have no stock of their own/);
    assert.equal(paging.pageURL(0, 20, { stock: "out" }), "/admin/products?offset=0&limit=20&include_total=1&stock=out");
    assert.equal(paging.pageURL(0, 20, { weightMissing: true, stock: "untracked" }), "/admin/products?offset=0&limit=20&include_total=1&weight_missing=true&stock=untracked");
    assert.equal(paging.pageURL(0, 20, { stock: "low" }), "/admin/products?offset=0&limit=20&include_total=1");
    for (const v of ["in_stock", "out", "backorder", "untracked"]) {
        assert.equal(paging.stockValue(v), v);
    }
    assert.equal(paging.stockValue(""), "");
    assert.equal(paging.stockValue(undefined), "");
    assert.equal(paging.emptyText({ stock: "in_stock", weightMissing: true }), "No products in this stock state.");
    assert.equal(paging.emptyText({ stock: "bogus" }), "No products.");
});
