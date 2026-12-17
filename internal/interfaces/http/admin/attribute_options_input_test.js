// Comma input of the attribute form with PR-1948 option objects.
const test = require("node:test");
const assert = require("node:assert");
const fs = require("fs");
const path = require("path");

function helpers() {
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const start = src.indexOf("function attributeOptionValue(");
    const end = src.indexOf("function renderAttributeCreate(");
    assert.ok(start > 0 && end > start, "helpers found in admin.js");
    return new Function(src.slice(start, end) + "\nreturn { attributeOptionsText, parseAttributeOptions };")();
}

const attr = {
    options: [
        { value: "books, magazines", label: "Books and magazines" },
        { value: "red", label: "Red", labels: { pl: "Czerwony" } },
        "blue",
    ],
};

test("options text lists values, objects and old strings", () => {
    const h = helpers();
    assert.strictEqual(h.attributeOptionsText(attr), "books, magazines, red, blue");
    assert.strictEqual(h.attributeOptionsText(null), "");
    assert.strictEqual(h.attributeOptionsText({ options: [{ label: "x" }] }), "");
});

test("an untouched input sends the options as loaded", () => {
    const h = helpers();
    assert.strictEqual(h.parseAttributeOptions("books, magazines, red, blue", attr), attr.options);
});

test("an edited input keeps labels of listed values", () => {
    const h = helpers();
    assert.deepStrictEqual(h.parseAttributeOptions(" red , green,,", attr), [attr.options[1], "green"]);
    assert.deepStrictEqual(h.parseAttributeOptions("", attr), []);
});

test("a new attribute sends plain values", () => {
    const h = helpers();
    assert.deepStrictEqual(h.parseAttributeOptions("", null), []);
    assert.deepStrictEqual(h.parseAttributeOptions("S, M", null), ["S", "M"]);
    assert.deepStrictEqual(h.parseAttributeOptions("hasOwnProperty", { options: [] }), ["hasOwnProperty"]);
});
