"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/media_size_choice.js");
    delete require.cache[resolved];
    return require(resolved);
}

test("normalize: empty is auto, case is ignored", () => {
    const c = load();
    assert.equal(c.normalize(""), "auto");
    assert.equal(c.normalize(undefined), "auto");
    assert.equal(c.normalize(" Large "), "large");
});

test("sizesFromAsset lists stored sizes small to large without WebP", () => {
    const c = load();
    assert.deepEqual(c.sizesFromAsset({ thumbnails: { large: "/l", small_webp: "/w", small: "/s", banner: "/b", medium: "/m" } }),
        ["small", "medium", "large", "banner"]);
    assert.deepEqual(c.sizesFromAsset({ thumbnails: {} }), ["small", "medium", "large"]);
    assert.deepEqual(c.sizesFromAsset(null), ["small", "medium", "large"]);
});

test("fieldHTML offers Auto, each size, Full size and keeps an unknown saved size", () => {
    const c = load();
    const html = c.fieldHTML("x", "huge");
    assert.ok(html.includes('name="image_size"'));
    const values = [...html.matchAll(/value="([^"]+)"/g)].map((m) => m[1]);
    assert.deepEqual(values, ["auto", "small", "medium", "large", "huge", "full"]);
    assert.ok(html.includes('value="huge" selected'));
    assert.ok(c.fieldHTML("x", "").includes('value="auto" selected'));
});

test("setSizes keeps the choice when the new file has it, else auto", () => {
    const c = load();
    const select = { value: "medium", innerHTML: "" };
    c.setSizes(select, ["small", "medium"]);
    assert.equal(select.value, "medium");
    c.setSizes(select, ["small"]);
    assert.equal(select.value, "auto");
    select.value = "full";
    c.setSizes(select, ["small"]);
    assert.equal(select.value, "full");
});
