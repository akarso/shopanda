"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/product_weight_field.js");
    delete require.cache[resolved];
    return require(resolved);
}

test("formatKg shows grams as kg", () => {
    const w = load();
    assert.equal(w.formatKg(1250), "1.25");
    assert.equal(w.formatKg(2000), "2");
    assert.equal(w.formatKg(1), "0.001");
    assert.equal(w.formatKg(0), "0");
    assert.equal(w.formatKg(null), "");
});

test("formatKgNumber shows an API kg number like formatKg (rate tiers, PR-2117)", () => {
    const w = load();
    assert.equal(w.formatKgNumber(1.25), "1.25");
    assert.equal(w.formatKgNumber(2), "2");
    assert.equal(w.formatKgNumber(0.001), "0.001");
    assert.equal(w.formatKgNumber(0.1 + 0.2), "0.3", "float noise is rounded to whole grams");
    assert.equal(w.formatKgNumber(0), "0");
    assert.equal(w.formatKgNumber(null), "");
    assert.equal(w.formatKgNumber("x"), "");
});

test("rate tier form takes kg as text and sends it as typed", () => {
    const fs = require("node:fs");
    const path = require("node:path");
    const admin = fs.readFileSync(path.join(__dirname, "dist", "admin.js"), "utf8");
    const start = admin.indexOf("function renderShippingZoneRatesPanel");
    const panel = admin.slice(start, admin.indexOf("\n    function ", start + 10));
    assert.match(panel, /name="min_weight" type="text" inputmode="decimal"/);
    assert.match(panel, /name="max_weight" type="text" inputmode="decimal"/);
    assert.doesNotMatch(panel, /parseFloat\(createForm\.elements\.(min|max)_weight/, "a comma must not become 0 kg");
    assert.match(panel, /min_weight: createForm\.elements\.min_weight\.value\.trim\(\)/);
    assert.match(panel, /ShopandaProductWeightField\.formatKgNumber\(rate\.min_weight\)/);
});

test("pickWeight reads both JSON spellings and defaults a new product to has weight", () => {
    const w = load();
    assert.deepEqual(w.pickWeight({ HasWeight: false, WeightGrams: 500 }), { hasWeight: false, grams: 500 });
    assert.deepEqual(w.pickWeight({ has_weight: true, weight_grams: null }), { hasWeight: true, grams: null });
    assert.deepEqual(w.pickWeight(null), { hasWeight: true, grams: null });
});

test("sectionHTML shows the weight and the missing note only when needed", () => {
    const w = load();
    const filled = w.sectionHTML({ HasWeight: true, WeightGrams: 1250 });
    assert.match(filled, /name="has_weight" checked/);
    assert.match(filled, /value="1.25"/);
    assert.match(filled, /data-weight-missing hidden/);
    const empty = w.sectionHTML({ HasWeight: true, WeightGrams: null });
    assert.doesNotMatch(empty, /data-weight-missing hidden/);
    const off = w.sectionHTML({ HasWeight: false, WeightGrams: null });
    assert.doesNotMatch(off, /name="has_weight" checked/);
    assert.match(off, /data-weight-missing hidden/);
});

test("appendPayload sends has_weight and the kg text", () => {
    const w = load();
    const form = { elements: { has_weight: { checked: true }, weight: { value: " 1,25 " } } };
    assert.deepEqual(w.appendPayload(form, {}), { has_weight: true, weight: "1,25" });
    form.elements.weight.value = "";
    assert.deepEqual(w.appendPayload(form, {}), { has_weight: true, weight: "" });
    assert.deepEqual(w.appendPayload({ elements: {} }, { a: 1 }), { a: 1 });
});

test("variantCellHTML is a kg text input with the variant weight", () => {
    const w = load();
    assert.match(w.variantCellHTML(40), /value="0.04"/);
    assert.match(w.variantCellHTML(null), /value=""/);
});

test("a new product leaves has_weight to the server until the box is changed", () => {
    const w = load();
    assert.match(w.sectionHTML(null), /data-weight-untouched/);
    assert.doesNotMatch(w.sectionHTML({ HasWeight: true }), /data-weight-untouched/);
    const box = { checked: true, hasAttribute: (n) => n === "data-weight-untouched" };
    assert.deepEqual(w.appendPayload({ elements: { has_weight: box, weight: { value: "" } } }, {}), { weight: "" });
});
