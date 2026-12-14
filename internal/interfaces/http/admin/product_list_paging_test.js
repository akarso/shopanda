"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const paging = require("./dist/product_list_paging.js");

test("pageURL asks for one row more than a page to know if there is a next page", () => {
    assert.equal(paging.pageURL(0, 20), "/admin/products?offset=0&limit=21");
    assert.equal(paging.pageURL(40, 20), "/admin/products?offset=40&limit=21");
});

test("pageSlice keeps one page and reports the next page", () => {
    const rows = Array.from({ length: 21 }, (_, i) => ({ id: "p" + i }));
    const full = paging.pageSlice(rows, 20);
    assert.equal(full.rows.length, 20);
    assert.equal(full.rows[19].id, "p19");
    assert.equal(full.hasNext, true);

    const last = paging.pageSlice(rows.slice(0, 20), 20);
    assert.equal(last.rows.length, 20);
    assert.equal(last.hasNext, false);

    assert.deepEqual(paging.pageSlice(null, 20), { rows: [], hasNext: false });
});

test("pagerHTML shows the range and enables only the possible moves", () => {
    const first = paging.pagerHTML(0, 20, 20, true);
    assert.match(first, /Products 1–20/);
    assert.match(first, /data-products-page="prev"[^>]*disabled/);
    assert.doesNotMatch(first, /data-products-page="next"[^>]*disabled/);

    const middle = paging.pagerHTML(20, 20, 7, false);
    assert.match(middle, /Products 21–27/);
    assert.doesNotMatch(middle, /data-products-page="prev"[^>]*disabled/);
    assert.match(middle, /data-products-page="next"[^>]*disabled/);

    assert.match(paging.pagerHTML(0, 20, 0, false), /No products/);
    assert.doesNotMatch(first, /\son[a-z]+=/, "no inline handlers (CSP)");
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
