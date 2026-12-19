"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/product_attribute_groups.js");
    delete require.cache[resolved];
    return require(resolved);
}

function attr(name, group, extra) {
    const meta = Object.assign({ attribute: true }, group ? { attribute_group: group, attribute_group_label: group.toUpperCase() } : {});
    return Object.assign({ name, type: "text", meta }, extra || {});
}

test("fieldsHTML wraps attribute fields per group and leaves core fields alone", () => {
    const g = load();
    const fields = [
        { name: "name", type: "text", meta: { scope: "translatable" } },
        attr("brand", "basic"),
        attr("ean", "basic"),
        attr("gpsr_x", "gpsr"),
        attr("fabric", ""),
    ];
    const html = g.fieldsHTML(fields, (f) => "[" + f.name + "]");
    assert.equal(html,
        "[name]" +
        '<fieldset class="product-attribute-group" data-attribute-group="basic"><legend>BASIC</legend>[brand][ean]</fieldset>' +
        '<fieldset class="product-attribute-group" data-attribute-group="gpsr"><legend>GPSR</legend>[gpsr_x]</fieldset>' +
        '<fieldset class="product-attribute-group" data-attribute-group="other"><legend>Other attributes</legend>[fabric]</fieldset>');
});

test("a hidden group is folded into a closed details element", () => {
    const g = load();
    const f = attr("brand", "basic");
    f.meta.attribute_group_hidden = true;
    const html = g.fieldsHTML([f], (x) => "[" + x.name + "]");
    assert.equal(html, '<details class="product-attribute-group" data-attribute-group="basic"><summary>BASIC (hidden group)</summary>[brand]</details>');
});

test("group labels are escaped", () => {
    const g = load();
    const f = attr("x", "g1");
    f.meta.attribute_group_label = '<b>"x"</b>';
    assert.match(g.fieldsHTML([f], () => ""), /<legend>&lt;b&gt;&quot;x&quot;&lt;\/b&gt;<\/legend>/);
});

test("needsEmptyOption only for optional attribute selects", () => {
    const g = load();
    assert.equal(g.needsEmptyOption(attr("condition", "basic", { type: "select" })), true);
    assert.equal(g.needsEmptyOption(attr("condition", "basic", { type: "select", required: true })), false);
    assert.equal(g.needsEmptyOption({ name: "status", type: "select", meta: { scope: "global" } }), false);
    assert.equal(g.needsEmptyOption(attr("ean", "basic")), false);
});

test("keepOrder keeps the group order and appends new codes", () => {
    const g = load();
    assert.deepEqual(g.keepOrder(["brand", "ean", "mpn"], ["ean", "brand", "zeta"]), ["brand", "ean", "zeta"]);
    assert.deepEqual(g.keepOrder(null, ["a", "b"]), ["a", "b"]);
    assert.deepEqual(g.keepOrder(["a"], []), []);
});

// PR-2157: groups a product chooses.
function perProduct(name, group, label) {
    const f = attr(name, group);
    f.meta.attribute_group_per_product = true;
    if (label !== undefined) {
        f.meta.attribute_group_label = label;
    }
    return f;
}

test("a group a product chooses is marked on its section", () => {
    const g = load();
    const hidden = perProduct("voltage", "electronics");
    hidden.meta.attribute_group_hidden = true;
    const html = g.fieldsHTML([attr("ean", "basic"), perProduct("size", "apparel"), hidden], (x) => "[" + x.name + "]");
    assert.equal(html,
        '<fieldset class="product-attribute-group" data-attribute-group="basic"><legend>BASIC</legend>[ean]</fieldset>' +
        '<fieldset class="product-attribute-group" data-attribute-group="apparel" data-attribute-group-per-product="true"><legend>APPAREL</legend>[size]</fieldset>' +
        '<details class="product-attribute-group" data-attribute-group="electronics" data-attribute-group-per-product="true"><summary>ELECTRONICS (hidden group)</summary>[voltage]</details>');
    const loose = attr("fabric", "");
    loose.meta.attribute_group_per_product = true;
    assert.doesNotMatch(g.fieldsHTML([loose], () => ""), /per-product/, "an ungrouped field is never a chosen group");
});

test("perProductGroups lists each chosen-kind group once, in field order", () => {
    const g = load();
    const fields = [attr("ean", "basic"), perProduct("size", "apparel", "Apparel"), perProduct("fit", "apparel", "Apparel"), perProduct("volt", "electronics", ""), { name: "name" }];
    assert.deepEqual(g.perProductGroups(fields), [{ code: "apparel", label: "Apparel" }, { code: "electronics", label: "electronics" }]);
    assert.deepEqual(g.perProductGroups(null), []);
});

test("selectHTML offers none and each group, marks the current one", () => {
    const g = load();
    const groups = [{ code: "apparel", label: "Apparel" }, { code: "electronics", label: "E & <x>" }];
    const html = g.selectHTML(groups, "electronics");
    assert.match(html, /^<div class="admin-field admin-form-wide"><label>Attribute group<select name="attribute_group" data-attribute-group-select>/);
    assert.match(html, /<option value="">None: show every group<\/option><option value="apparel">Apparel<\/option><option value="electronics" selected>E &amp; &lt;x&gt;<\/option><\/select>/);
    assert.match(html, /<small class="admin-form-hint">Choose the group this product belongs to/);
    assert.match(g.selectHTML(groups, ""), /<option value="" selected>None/);
    assert.equal(g.selectHTML([], ""), "", "nothing to choose: no select");
    assert.equal(g.selectHTML(null, null), "");
});

test("selectHTML keeps a chosen group that can no longer be chosen", () => {
    const g = load();
    const html = g.selectHTML([], 'old"one');
    assert.match(html, /<option value="">None: show every group<\/option><option value="old&quot;one" selected>old&quot;one \(no longer a group to choose\)<\/option>/);
    assert.doesNotMatch(g.selectHTML([{ code: "a", label: "A" }], "a"), /no longer/);
});

function fakeControl(disabled) {
    const attrs = {};
    return {
        disabled: !!disabled,
        setAttribute: (k, v) => { attrs[k] = v; },
        hasAttribute: (k) => Object.prototype.hasOwnProperty.call(attrs, k),
        removeAttribute: (k) => { delete attrs[k]; }
    };
}

function fakeSection(code, controls) {
    return {
        hidden: false,
        getAttribute: (k) => (k === "data-attribute-group" ? code : null),
        querySelectorAll: (sel) => {
            assert.equal(sel, "input, select, textarea");
            return controls;
        }
    };
}

function fakeRoot(sections) {
    return {
        querySelectorAll: (sel) => {
            assert.equal(sel, "[data-attribute-group-per-product]");
            return sections;
        }
    };
}

test("applyChoice shows the chosen group, hides and disables the others, and undoes it", () => {
    const g = load();
    const size = fakeControl();
    const volt = fakeControl();
    const locked = fakeControl(true);
    const apparel = fakeSection("apparel", [size]);
    const electronics = fakeSection("electronics", [volt, locked]);
    const root = fakeRoot([apparel, electronics]);

    assert.equal(g.applyChoice(root, "apparel"), "apparel");
    assert.equal(apparel.hidden, false);
    assert.equal(size.disabled, false);
    assert.equal(electronics.hidden, true);
    assert.equal(volt.disabled, true);
    assert.equal(locked.disabled, true);

    assert.equal(g.applyChoice(root, "electronics"), "electronics");
    assert.equal(apparel.hidden, true);
    assert.equal(size.disabled, true);
    assert.equal(electronics.hidden, false);
    assert.equal(volt.disabled, false);
    assert.equal(locked.disabled, true, "a control disabled for another reason stays disabled");

    assert.equal(g.applyChoice(root, ""), "", "none: every group shows");
    assert.equal(apparel.hidden, false);
    assert.equal(size.disabled, false);
    assert.equal(electronics.hidden, false);

    g.applyChoice(root, "apparel");
    assert.equal(g.applyChoice(root, "retired"), "", "a code with no section: every group shows");
    assert.equal(electronics.hidden, false);
    assert.equal(volt.disabled, false);
    assert.equal(locked.disabled, true);
});

test("bindSelect applies the current choice and follows changes", () => {
    const g = load();
    const apparel = fakeSection("apparel", []);
    const electronics = fakeSection("electronics", []);
    let onChange = null;
    const select = { value: "electronics", addEventListener: (ev, fn) => { assert.equal(ev, "change"); onChange = fn; } };
    const form = fakeRoot([apparel, electronics]);
    form.querySelector = (sel) => (sel === "[data-attribute-group-select]" ? select : null);
    g.bindSelect(form);
    assert.equal(apparel.hidden, true);
    assert.equal(electronics.hidden, false);
    select.value = "apparel";
    onChange();
    assert.equal(apparel.hidden, false);
    assert.equal(electronics.hidden, true);
    assert.doesNotThrow(() => g.bindSelect({ querySelector: () => null }));
    assert.doesNotThrow(() => g.bindSelect(null));
});

test("appendPayload sends attribute_group only when the select is there", () => {
    const g = load();
    const payload = {};
    g.appendPayload({ elements: { attribute_group: { value: "apparel" } } }, payload);
    assert.deepEqual(payload, { attribute_group: "apparel" });
    g.appendPayload({ elements: { attribute_group: { value: "" } } }, payload);
    assert.deepEqual(payload, { attribute_group: "" });
    const untouched = {};
    g.appendPayload({ elements: {} }, untouched);
    g.appendPayload(null, untouched);
    assert.deepEqual(untouched, {});
});
