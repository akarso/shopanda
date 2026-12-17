"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const paging = require("./dist/media_picker_paging.js");

test("listURL asks one file more than a page and sends the trimmed search", () => {
    assert.equal(paging.listURL("", 0, 24), "/admin/media?offset=0&limit=25");
    assert.equal(paging.listURL("  boot red&1 ", 48, 24), "/admin/media?offset=48&limit=25&q=boot%20red%261");
    assert.equal(paging.listURL("mug", 0, 24, "image"), "/admin/media?offset=0&limit=25&type=image&q=mug");
    assert.equal(paging.listURL("", 24, 24, "pdf"), "/admin/media?offset=24&limit=25&type=pdf");
    assert.equal(paging.listURL("", 0, 24, "a&b"), "/admin/media?offset=0&limit=25&type=a%26b");
});

test("searchHTML keeps the term, caps its length and has no inline handlers", () => {
    const html = paging.searchHTML('a"b');
    assert.match(html, /data-media-picker-search/);
    assert.match(html, /name="q"[^>]*maxlength="100"/);
    assert.match(html, /value="a&quot;b"/);
    assert.doesNotMatch(html, /\son[a-z]+=/);
});

test("pageSlice and pagerHTML", () => {
    const page = paging.pageSlice(Array.from({ length: 25 }, (_, i) => ({ id: "a" + i })), 24);
    assert.equal(page.rows.length, 24);
    assert.equal(page.hasNext, true);
    assert.equal(paging.pageSlice(null, 24).rows.length, 0);
    const first = paging.pagerHTML(0, 24, 24, true);
    assert.match(first, /Files 1–24/);
    assert.match(first, /data-media-picker-page="prev"[^>]*disabled/);
    assert.doesNotMatch(first, /data-media-picker-page="next"[^>]*disabled/);
    assert.match(paging.pagerHTML(24, 24, 3, false), /data-media-picker-page="next"[^>]*disabled/);
    assert.equal(paging.pagerHTML(0, 24, 3, false), "", "one page needs no pager");
});

test("emptyText names the search", () => {
    assert.equal(paging.emptyText(""), "No media uploaded yet.");
    assert.equal(paging.emptyText(" boot "), "No files match “boot”.");
});

test("the picker uses the module; index.html loads it before admin.js", () => {
    const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
    const pos = index.indexOf('src="/admin/media_picker_paging.js"');
    assert.ok(pos > 0 && pos < index.indexOf('src="/admin/admin.js"'));
    const admin = fs.readFileSync(path.join(__dirname, "dist", "admin.js"), "utf8");
    const picker = admin.slice(admin.indexOf("function openMediaPicker("), admin.indexOf("function mountMediaPickerUpload("));
    assert.match(picker, /var paging = ShopandaMediaPickerPaging;/);
    // Images by default; opts.kind "pdf" lists PDFs (PR-1962c2).
    assert.match(picker, /var kind = \(opts && opts\.kind === "pdf"\) \? "pdf" : "image";/);
    assert.match(picker, /paging\.listURL\(state\.search, state\.offset, MEDIA_PICKER_PAGE_SIZE, kind\)/);
    assert.match(picker, /kind === "pdf" \? 'Select Document' : 'Select Image'/);
    assert.match(picker, /mountMediaPickerUpload\(document\.getElementById\("media-picker-upload"\), msg, choose, kind\)/);
    assert.doesNotMatch(picker, /limit=100/);
});
