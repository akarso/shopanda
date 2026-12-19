"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/batch_change_form.js");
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

function fakeEl(extra) {
    const listeners = {};
    return Object.assign({
        listeners,
        innerHTML: "",
        textContent: "",
        disabled: false,
        checked: false,
        addEventListener(type, fn) { listeners[type] = fn; },
        fire(type) { return listeners[type] && listeners[type].call(this, { preventDefault() {} }); }
    }, extra);
}

function fakePage(rowIDs) {
    const openBtn = fakeEl();
    const countEl = fakeEl();
    const panel = fakeEl();
    const host = fakeEl({
        querySelector(sel) {
            return { "[data-batch-open]": openBtn, "[data-batch-count]": countEl, "[data-batch-panel]": panel }[sel] || null;
        }
    });
    const rows = rowIDs.map((id) => fakeEl({ getAttribute: () => id }));
    const selectAll = fakeEl();
    const gridBox = fakeEl({
        querySelector: (sel) => (sel === "[data-batch-select-all]" ? selectAll : null),
        querySelectorAll: () => rows
    });
    return { host, gridBox, openBtn, countEl, panel, rows, selectAll };
}

function sharedSelection(ids) {
    const list = ids.slice();
    return {
        has: (id) => list.includes(id),
        set(id, on) {
            const i = list.indexOf(id);
            if (on && i < 0) list.push(id);
            if (!on && i >= 0) list.splice(i, 1);
        },
        list: () => list.slice(),
        size: () => list.length,
        clear() { list.length = 0; }
    };
}

test("mount with a selection keeps picks from other pages and sends them all", async () => {
    const page = fakePage(["c", "d"]);
    const selection = sharedSelection(["a", "b", "c"]);
    const posts = [];
    ui.mount({
        host: page.host,
        gridBox: page.gridBox,
        selection,
        api: (url, options) => {
            if (options && options.method === "POST") {
                posts.push(JSON.parse(options.body));
                return Promise.resolve({ data: { updated: 4 } });
            }
            return Promise.resolve({ data: { attributes: [], max_products: 500 } });
        },
        errorMessage: (_, fallback) => fallback
    });
    assert.equal(page.rows[0].checked, true, "row picked on another visit is ticked");
    assert.equal(page.rows[1].checked, false);
    assert.equal(page.countEl.textContent, "3 selected");
    assert.equal(page.openBtn.disabled, false);

    page.rows[1].checked = true;
    page.rows[1].fire("change");
    assert.deepEqual(selection.list(), ["a", "b", "c", "d"]);
    assert.equal(page.countEl.textContent, "4 selected");

    page.selectAll.checked = false;
    page.selectAll.fire("change");
    assert.deepEqual(selection.list(), ["a", "b"], "select-all off drops only this page");
    page.selectAll.checked = true;
    page.selectAll.fire("change");
    assert.deepEqual(selection.list(), ["a", "b", "c", "d"]);
    assert.equal(posts.length, 0);
});

test("mount with a selection sends every selected id and clears after a save", async () => {
    const page = fakePage(["c"]);
    const selection = sharedSelection(["a", "c"]);
    const posts = [];
    const attrs = [{ code: "eco", label: "Eco", type: "boolean" }];
    ui.mount({
        host: page.host,
        gridBox: page.gridBox,
        selection,
        api: (url, options) => {
            if (options && options.method === "POST") {
                posts.push(JSON.parse(options.body));
                return Promise.resolve({ data: { updated: 2 } });
            }
            return Promise.resolve({ data: { attributes: attrs, max_products: 500 } });
        },
        errorMessage: (_, fallback) => fallback
    });
    const fields = {
        '[data-batch-change="eco"]': { checked: true },
        '[data-batch-value="eco"]': { value: "true" },
        'button[type="submit"]': fakeEl()
    };
    const form = fakeEl({
        querySelector: (sel) => fields[sel] || fakeEl(),
        querySelectorAll: () => []
    });
    page.panel.querySelector = () => form;
    await page.openBtn.fire("click");
    await form.fire("submit");
    await new Promise((r) => setImmediate(r));
    assert.deepEqual(posts, [{ product_ids: ["a", "c"], attributes: { eco: true } }]);
    assert.equal(selection.size(), 0);
    assert.equal(page.rows[0].checked, false);
    assert.equal(page.countEl.textContent, "0 selected");
});

test("mount refuses more than max_products selected across pages", async () => {
    const page = fakePage(["x"]);
    const ids = Array.from({ length: 3 }, (_, i) => "id" + i);
    ui.mount({
        host: page.host,
        gridBox: page.gridBox,
        selection: sharedSelection(ids),
        api: () => Promise.resolve({ data: { attributes: [], max_products: 2 } }),
        errorMessage: (_, fallback) => fallback
    });
    await page.openBtn.fire("click");
    await new Promise((r) => setImmediate(r));
    assert.match(page.panel.innerHTML, /Select at most 2 products at once/);
});

// PR-1913j: tax class row.
test("formHTML puts a disabled Tax class row first when classes are listed", () => {
    const html = ui.formHTML([], 2, ["standard", "reduced", "zero", "digital"]);
    assert.match(html, /data-batch-tax-change/);
    assert.match(html, /<select data-batch-tax-value[^>]*disabled><option value="">Shop default<\/option><option value="standard">Standard<\/option><option value="reduced">Reduced<\/option>/);
    assert.doesNotMatch(html, /No attributes defined yet/);
    assert.doesNotMatch(html, /type="submit" disabled/);
    assert.doesNotMatch(ui.formHTML(attrs, 1), /data-batch-tax-change/, "no row without classes");
});

test("buildRequest sends tax_class only when its Change is ticked", () => {
    assert.deepEqual(ui.buildRequest(attrs, {}, { change: true, value: "reduced" }),
        { ok: true, body: { attributes: {}, tax_class: "reduced" } });
    assert.deepEqual(ui.buildRequest(attrs, {}, { change: true, value: "" }).body.tax_class, "");
    assert.deepEqual(ui.buildRequest(attrs, { color: { change: true, value: "red" } }, { change: false, value: "zero" }),
        { ok: true, body: { attributes: { color: "red" } } });
    const none = ui.buildRequest(attrs, {}, { change: false, value: "zero" });
    assert.equal(none.ok, false);
    assert.match(none.error, /tax class/);
    assert.equal(ui.buildRequest(attrs, { weight: { change: true, value: "heavy" } }, { change: true, value: "zero" }).ok, false);
});

test("mount posts the tax class from the form", async () => {
    const page = fakePage(["a"]);
    page.rows[0].checked = true;
    const posts = [];
    ui.mount({
        host: page.host,
        gridBox: page.gridBox,
        api: (url, options) => {
            if (options && options.method === "POST") {
                posts.push(JSON.parse(options.body));
                return Promise.resolve({ data: { updated: 1 } });
            }
            return Promise.resolve({ data: { attributes: [], tax_classes: ["standard", "reduced"], max_products: 500 } });
        },
        errorMessage: (_, fallback) => fallback
    });
    const fields = {
        "[data-batch-tax-change]": fakeEl({ checked: true }),
        "[data-batch-tax-value]": { value: "reduced" },
        'button[type="submit"]': fakeEl()
    };
    const form = fakeEl({
        querySelector: (sel) => fields[sel] || fakeEl(),
        querySelectorAll: () => []
    });
    page.panel.querySelector = () => form;
    await page.openBtn.fire("click");
    await new Promise((r) => setImmediate(r));
    assert.match(page.panel.innerHTML, /data-batch-tax-change/);
    await form.fire("submit");
    await new Promise((r) => setImmediate(r));
    assert.deepEqual(posts, [{ product_ids: ["a"], attributes: {}, tax_class: "reduced" }]);
});

// PR-2157b: attribute group row.
test("formHTML adds the Attribute group row after the tax class, with none and each group", () => {
    const html = ui.formHTML([], 2, ["standard"], [{ code: "apparel", label: "Apparel" }, { code: "e&e", label: "" }]);
    assert.match(html, /data-batch-tax-change[\s\S]*<td>Attribute group<\/td>/, "after the tax class row");
    assert.match(html, /<input type="checkbox" data-batch-group-change aria-label="Change Attribute group"> Change/);
    assert.match(html, /<select data-batch-group-value aria-label="Attribute group value" disabled><option value="">None: show every group<\/option><option value="apparel">Apparel<\/option><option value="e&amp;e">e&amp;e<\/option><\/select>/);
    assert.doesNotMatch(ui.formHTML([], 1, ["standard"]), /data-batch-group-change/, "no row without groups");
    assert.match(ui.formHTML([], 1, [], []), /<button type="submit" disabled>/, "no rows: nothing to apply");
    assert.match(ui.formHTML([], 1, [], [{ code: "a", label: "A" }]), /<button type="submit">Apply/, "the group row alone can be applied");
});

test("buildRequest sends attribute_group only when its Change is ticked", () => {
    assert.deepEqual(ui.buildRequest(attrs, {}, null, { change: true, value: "apparel" }),
        { ok: true, body: { attributes: {}, attribute_group: "apparel" } });
    assert.equal(ui.buildRequest(attrs, {}, null, { change: true, value: null }).body.attribute_group, "");
    assert.deepEqual(ui.buildRequest(attrs, {}, { change: true, value: "zero" }, { change: false, value: "apparel" }).body,
        { attributes: {}, tax_class: "zero" });
    const none = ui.buildRequest(attrs, {}, { change: false }, { change: false, value: "apparel" });
    assert.equal(none.ok, false);
    assert.match(none.error, /the attribute group/);
});

test("readGroupEntry reads the group row", () => {
    const fields = { "[data-batch-group-change]": { checked: true }, "[data-batch-group-value]": { value: "apparel" } };
    assert.deepEqual(ui.readGroupEntry({ querySelector: (sel) => fields[sel] || null }), { change: true, value: "apparel" });
    assert.deepEqual(ui.readGroupEntry({ querySelector: () => null }), { change: false, value: "" });
});

test("mount shows the group row from the server and posts the group", async () => {
    const page = fakePage(["a"]);
    page.rows[0].checked = true;
    const posts = [];
    ui.mount({
        host: page.host,
        gridBox: page.gridBox,
        api: (url, options) => {
            if (options && options.method === "POST") {
                posts.push(JSON.parse(options.body));
                return Promise.resolve({ data: { updated: 1 } });
            }
            return Promise.resolve({ data: { attributes: [], tax_classes: [], attribute_groups: [{ code: "apparel", label: "Apparel" }], max_products: 500 } });
        },
        errorMessage: (_, fallback) => fallback
    });
    const groupChange = fakeEl({ checked: true });
    const groupValue = { value: "apparel", disabled: true };
    const fields = {
        "[data-batch-group-change]": groupChange,
        "[data-batch-group-value]": groupValue,
        'button[type="submit"]': fakeEl()
    };
    const form = fakeEl({
        querySelector: (sel) => fields[sel] || fakeEl(),
        querySelectorAll: () => []
    });
    page.panel.querySelector = () => form;
    await page.openBtn.fire("click");
    await new Promise((r) => setImmediate(r));
    assert.match(page.panel.innerHTML, /data-batch-group-change/);
    await groupChange.fire("change");
    assert.equal(groupValue.disabled, false, "ticking Change enables the value");
    await form.fire("submit");
    await new Promise((r) => setImmediate(r));
    assert.deepEqual(posts, [{ product_ids: ["a"], attributes: {}, attribute_group: "apparel" }]);
});
