// PR-1957b: the admin order view shows an enum line value's label.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
const m = src.match(/    function orderExtensionValueText\(ext\) \{[\s\S]*?\n    \}\n/);
assert.ok(m, "admin.js defines orderExtensionValueText");
const orderExtensionValueText = new Function(m[0] + "return orderExtensionValueText;")();

test("label with the stored value after it", () => {
    assert.equal(orderExtensionValueText({ value: "red", value_label: "Czerwony" }), "Czerwony (red)");
    assert.equal(orderExtensionValueText({ value: "gold, matte", value_label: "gold, matte" }), "gold, matte");
    assert.equal(orderExtensionValueText({ value: "Hello" }), "Hello");
    assert.equal(orderExtensionValueText({ value: 3, value_label: "" }), "3");
    assert.equal(orderExtensionValueText({ value: false }), "false");
    assert.equal(orderExtensionValueText({ value: null }), "");
    assert.equal(orderExtensionValueText({}), "");
});

test("the order normalizer keeps value_label", () => {
    const pickSrc = src.match(/    function pick\([\s\S]*?\n    \}\n/);
    const normSrc = src.match(/    function normalizeOrderItemExtensions\(items\) \{[\s\S]*?\n    \}\n/);
    assert.ok(pickSrc && normSrc, "admin.js defines pick and normalizeOrderItemExtensions");
    const norm = new Function(pickSrc[0] + normSrc[0] + "return normalizeOrderItemExtensions;")();
    const [ext] = norm([{ field_code: "acme.gift.wrap", label: "Wrap", type: "enum", value: "red", value_label: "Czerwony" }]);
    assert.equal(ext.value_label, "Czerwony");
    assert.equal(orderExtensionValueText(ext), "Czerwony (red)");
    assert.equal(norm([{ FieldCode: "a", Value: "x", ValueLabel: "X" }])[0].value_label, "X");
});

test("the order detail uses it", () => {
    assert.match(src, /esc\(orderExtensionValueText\(ext\)\)/);
});
