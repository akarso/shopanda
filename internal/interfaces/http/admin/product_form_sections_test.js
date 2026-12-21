"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/product_form_sections.js");
    delete require.cache[resolved];
    return require(resolved);
}

function attr(name) {
    return { name: name, type: "text", meta: { attribute: true, attribute_group: "basic" } };
}

// Section ids in page order, with the markup inside each.
function sections(html) {
    const out = [];
    const re = /<section class="admin-form-section" id="product-form-section-([a-z-]+)" aria-labelledby="product-form-section-\1-title"><h3 id="product-form-section-\1-title">([^<]*)<\/h3>(.*?)<\/section>(?=<section class="admin-form-section"|$)/g;
    let m;
    while ((m = re.exec(html)) !== null) {
        out.push([m[1], m[2], m[3]]);
    }
    return out;
}

test("formHTML puts the fields in titled sections, in page order", () => {
    const s = load();
    const fields = [{ name: "name", meta: { scope: "translatable" } }, attr("brand"), { name: "status", meta: { attribute: false } }, attr("ean")];
    const html = s.formHTML(fields, (f) => "[" + f.name + "]", {
        attributes: (list) => "{" + list.map((f) => f.name).join(",") + "}",
        price: "<P>",
        shipping: "<S>",
        media: "<M>"
    });
    assert.deepEqual(sections(html), [
        ["general", "General", "[name][status]"],
        ["attributes", "Attributes", "{brand,ean}"],
        ["price", "Price and tax", "<P>"],
        ["shipping", "Shipping", "<S>"],
        ["media", "Media", "<M>"]
    ]);
    assert.equal(sections(html).map((x) => x[2]).join(""), html.replace(/<section[^>]*><h3[^>]*>[^<]*<\/h3>/g, "").replace(/<\/section>/g, ""));
});

test("formHTML leaves out a section with nothing to show", () => {
    const s = load();
    let called = false;
    const html = s.formHTML([{ name: "name" }], (f) => "[" + f.name + "]", {
        attributes: () => { called = true; return "{}"; },
        price: "",
        media: "<M>"
    });
    assert.equal(called, false, "no attribute fields: the attributes part is not asked for");
    assert.deepEqual(sections(html).map((x) => x[0]), ["general", "media"]);
    assert.equal(s.formHTML([], () => "x", {}), "");
    assert.equal(s.formHTML(null, () => "x"), "");
});

test("formHTML: without an attributes renderer the attribute fields are left out of General", () => {
    const s = load();
    const html = s.formHTML([{ name: "name" }, attr("brand")], (f) => "[" + f.name + "]", {});
    assert.deepEqual(sections(html), [["general", "General", "[name]"]]);
});

test("sectionHTML escapes the id and title, and is empty without a body", () => {
    const s = load();
    assert.equal(s.sectionHTML("x", "T", ""), "");
    assert.equal(
        s.sectionHTML('a"b', "Price & <tax>", "B"),
        '<section class="admin-form-section" id="product-form-section-a&quot;b" aria-labelledby="product-form-section-a&quot;b-title">' +
        '<h3 id="product-form-section-a&quot;b-title">Price &amp; &lt;tax&gt;</h3>B</section>'
    );
});

// PR-2157: the groups a product chooses get their own section, after
// General, with the select.
test("formHTML puts the groups a product chooses in the Attribute group section", () => {
    const s = load();
    const chosen = (name) => ({ name: name, meta: { attribute: true, attribute_group: "apparel", attribute_group_per_product: true } });
    const loose = { name: "fabric", meta: { attribute: true, attribute_group_per_product: true } };
    let seen = null;
    const html = s.formHTML([{ name: "name" }, attr("ean"), chosen("size"), loose], (f) => "[" + f.name + "]", {
        attributes: (list) => "{" + list.map((f) => f.name).join(",") + "}",
        attributeGroup: (list) => { seen = list.map((f) => f.name); return "<SEL>" + seen.join(","); }
    });
    assert.deepEqual(seen, ["size"]);
    assert.deepEqual(sections(html), [
        ["general", "General", "[name]"],
        ["attribute-group", "Attribute group", "<SEL>size"],
        ["attributes", "Attributes", "{ean,fabric}"]
    ]);
    let calls = 0;
    const empty = s.formHTML([{ name: "name" }], (f) => "[" + f.name + "]", { attributeGroup: (list) => { calls++; assert.deepEqual(list, []); return "<SEL>"; } });
    assert.equal(calls, 1, "asked with no fields: a product may still have a group chosen");
    assert.deepEqual(sections(empty).map((x) => x[0]), ["general", "attribute-group"]);
    assert.deepEqual(sections(s.formHTML([{ name: "name" }], () => "x", { attributeGroup: () => "" })).map((x) => x[0]), ["general"]);
});
