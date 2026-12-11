"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/product_batch_attributes_ui.js");

const attrs = [
    { code: "color", label: "Color", type: "select", options: ["red", "blue"] },
    { code: "weight", label: "Weight", type: "number" },
    { code: "eco", label: "Eco", type: "boolean" },
    { code: "brand", label: "Brand", type: "text", required: true }
];

test("formHTML lists each attribute with a Change checkbox and a disabled value", () => {
    const html = ui.formHTML(attrs, 3);
    assert.match(html, /Update attributes on 3 selected products/);
    for (const a of attrs) {
        assert.match(html, new RegExp('data-batch-change="' + a.code + '"'));
        assert.match(html, new RegExp('data-batch-value="' + a.code + '"[^>]*disabled'));
    }
    assert.match(html, /<option value="">\(empty\)<\/option><option value="red">/);
    assert.match(html, /Brand \(required\)/);
    assert.doesNotMatch(html, /\son[a-z]+=/, "no inline handlers (CSP)");
});

test("formHTML escapes labels and options", () => {
    const html = ui.formHTML([{ code: "x", label: "<b>", type: "select", options: ['"q"'] }], 1);
    assert.match(html, /&lt;b&gt;/);
    assert.match(html, /&quot;q&quot;/);
    assert.match(html, /1 selected product</);
});

test("buildAttributes sends only ticked attributes with typed values", () => {
    const built = ui.buildAttributes(attrs, {
        color: { change: true, value: "blue" },
        weight: { change: true, value: "2.5" },
        eco: { change: true, value: "false" },
        brand: { change: false, value: "Acme" }
    });
    assert.equal(built.ok, true);
    assert.deepEqual(built.attributes, { color: "blue", weight: 2.5, eco: false });
});

test("buildAttributes maps empty number and empty select to null", () => {
    const built = ui.buildAttributes(attrs, {
        color: { change: true, value: "" },
        weight: { change: true, value: " " }
    });
    assert.deepEqual(built.attributes, { color: null, weight: null });
});

test("buildAttributes refuses nothing ticked and a bad number", () => {
    assert.equal(ui.buildAttributes(attrs, { color: { change: false, value: "red" } }).ok, false);
    const bad = ui.buildAttributes(attrs, { weight: { change: true, value: "heavy" } });
    assert.equal(bad.ok, false);
    assert.match(bad.error, /Weight must be a number/);
});

test("readEntries and selectedIDs read the DOM state", () => {
    const els = {
        '[data-batch-change="color"]': { checked: true },
        '[data-batch-value="color"]': { value: "red" },
        '[data-batch-change="weight"]': { checked: false },
        '[data-batch-value="weight"]': { value: "7" }
    };
    const form = { querySelector: (sel) => els[sel] || null };
    const entries = ui.readEntries(form, attrs.slice(0, 2));
    assert.deepEqual(entries, {
        color: { change: true, value: "red" },
        weight: { change: false, value: "7" }
    });

    const box = (id, checked) => ({ checked, getAttribute: () => id });
    const grid = { querySelectorAll: () => [box("a", true), box("b", false), box("c", true)] };
    assert.deepEqual(ui.selectedIDs(grid), ["a", "c"]);
});
