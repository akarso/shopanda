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

test("fieldsHTML puts extra html right after the named group", () => {
    const g = load();
    const fields = [{ name: "name", type: "text" }, attr("brand", "basic"), attr("gpsr_x", "gpsr")];
    const html = g.fieldsHTML(fields, (f) => "[" + f.name + "]", { afterGroup: "basic", html: "<W>" });
    assert.equal(html.replace(/<fieldset[^>]*><legend>[^<]*<\/legend>/g, "{").replace(/<\/fieldset>/g, "}"), "[name]{[brand]}<W>{[gpsr_x]}");
});

test("fieldsHTML falls back before the first group, or to the end", () => {
    const g = load();
    const extra = { afterGroup: "basic", html: "<W>" };
    const strip = (h) => h.replace(/<fieldset[^>]*><legend>[^<]*<\/legend>/g, "{").replace(/<\/fieldset>/g, "}");
    assert.equal(strip(g.fieldsHTML([{ name: "name" }, attr("gpsr_x", "gpsr")], (f) => "[" + f.name + "]", extra)), "[name]<W>{[gpsr_x]}");
    assert.equal(strip(g.fieldsHTML([{ name: "name" }], (f) => "[" + f.name + "]", extra)), "[name]<W>");
    assert.equal(strip(g.fieldsHTML([attr("brand", "basic")], (f) => "[" + f.name + "]", extra)), "{[brand]}<W>");
});
