"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const pager = require("./dist/admin_pager.js");
const { installPickerDOM } = require("./picker_fake_dom_helper.js");

test("pageItems: first and last always, two around the current, gaps", () => {
    assert.deepEqual(pager.pageItems(1, 1), [1]);
    assert.deepEqual(pager.pageItems(1, 5), [1, 2, 3, 4, 5]);
    assert.deepEqual(pager.pageItems(6, 100), [1, "gap", 4, 5, 6, 7, 8, "gap", 100]);
    assert.deepEqual(pager.pageItems(4, 100), [1, 2, 3, 4, 5, 6, "gap", 100]);
    assert.deepEqual(pager.pageItems(5, 100), [1, 2, 3, 4, 5, 6, 7, "gap", 100], "a one-page gap shows the page");
    assert.deepEqual(pager.pageItems(97, 100), [1, "gap", 95, 96, 97, 98, 99, 100]);
    assert.deepEqual(pager.pageItems(96, 100), [1, "gap", 94, 95, 96, 97, 98, 99, 100]);
    assert.deepEqual(pager.pageItems(100, 100), [1, "gap", 98, 99, 100]);
    assert.deepEqual(pager.pageItems(1, 100), [1, 2, 3, "gap", 100]);
});

test("rangeText and clampPage", () => {
    assert.equal(pager.rangeText(2, 50, 4812, "Orders"), "Orders 51–100 of 4,812");
    assert.equal(pager.rangeText(97, 50, 4812, "Orders"), "Orders 4,801–4,812 of 4,812");
    assert.equal(pager.rangeText(1, 50, 0, "Texts"), "No texts");
    assert.equal(pager.clampPage(9, 3), 3);
    assert.equal(pager.clampPage(0, 3), 1);
    assert.equal(pager.clampPage(-2, 3), 1);
    assert.equal(pager.clampPage("x", 3), 1);
    assert.equal(pager.clampPage(2, 0), 1);
});

test("pagerHTML: nav label, current page, disabled ends, size select", () => {
    const html = pager.pagerHTML({ page: 6, size: 50, total: 4812, noun: "Texts", label: "Text pages", sizes: [20, 50, 100] });
    assert.match(html, /^<nav class="admin-pager" aria-label="Text pages">/);
    assert.match(html, /data-pager-page="1">First<\/button>/);
    assert.match(html, /data-pager-page="5">Previous<\/button>/);
    assert.match(html, /data-pager-page="6" aria-current="page" aria-label="Page 6">6<\/button>/);
    assert.match(html, /data-pager-page="97" aria-label="Page 97">97<\/button><button[^>]*data-pager-page="7">Next/);
    assert.match(html, /data-pager-page="97">Last<\/button>/);
    assert.equal((html.match(/admin-pager-gap/g) || []).length, 2);
    assert.match(html, /role="status" aria-live="polite">Texts 251–300 of 4,812<\/span>/);
    assert.match(html, /<option value="50" selected>50<\/option>/);

    const one = pager.pagerHTML({ page: 1, size: 50, total: 3, noun: "Texts" });
    assert.match(one, /data-pager-page="1" disabled>First/);
    assert.match(one, /data-pager-page="0" disabled>Previous/);
    assert.match(one, /data-pager-page="2" disabled>Next/);
    assert.match(one, /data-pager-page="1" disabled>Last/);
    assert.match(one, /aria-label="Pages"/);
    assert.doesNotMatch(one, /data-pager-size/);

    const clamped = pager.pagerHTML({ page: 9, size: 50, total: 120, noun: "Texts" });
    assert.match(clamped, /data-pager-page="3" aria-current="page"/);
    assert.match(clamped, /Texts 101–120 of 120/);
});

test("pagerHTML without a total: First / Previous / Next only", () => {
    const html = pager.pagerHTML({ page: 3, size: 20, total: null, hasNext: true, noun: "Jobs" });
    assert.doesNotMatch(html, /Last|aria-current/);
    assert.match(html, /data-pager-page="4">Next/);
    assert.match(html, /Jobs from 41/);
    assert.match(pager.pagerHTML({ page: 3, size: 20, hasNext: false, noun: "Jobs" }), /data-pager-page="4" disabled>Next/);
});

test("bind calls back with the target page and size; current and disabled do nothing", () => {
    installPickerDOM();
    const host = document.createElement("div");
    host.innerHTML = pager.pagerHTML({ page: 1, size: 50, total: 200, noun: "Texts", sizes: [20, 50] });
    const pages = [];
    const sizes = [];
    pager.bind(host, (p) => pages.push(p), (s) => sizes.push(s));
    host.querySelector('[data-pager-page="4"]').dispatchEvent({ type: "click" });
    host.querySelector('[aria-current="page"]').dispatchEvent({ type: "click" });
    host.querySelector('[data-pager-page="0"]').dispatchEvent({ type: "click" });
    const select = host.querySelector("[data-pager-size]");
    select.value = "20";
    select.dispatchEvent({ type: "change" });
    assert.deepEqual(pages, [4]);
    assert.deepEqual(sizes, [20]);
});

test("admin.js puts the shared pager on Storefront Wording", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderWordingPage("), src.indexOf("function renderEmailTemplatesGrid("));
    assert.match(render, /ShopandaAdminPager\.pagerHTML\(\{ page: p\.page, size: state\.size, total: filtered\.length, noun: "Texts", label: "Text pages", sizes: WORDING_PAGE_SIZES \}\)/);
    assert.match(render, /ShopandaAdminPager\.bind\(grid, function \(page\) \{\s*state\.page = page;\s*paint\(true\);/);
    assert.match(render, /state\.size = size;\s*state\.page = 1;/);
    assert.doesNotMatch(render, /wording-pager|data-action="prev"/);
});
