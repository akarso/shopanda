// PR-2159: the one icon button of the admin.
const test = require("node:test");
const assert = require("node:assert/strict");
const icons = require("./dist/admin_icon_button.js");

const svg = (id) => '<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + id + '"></use></svg>';

test("svg is a decorative sprite icon", () => {
    assert.equal(icons.svg("arrow-up"), svg("arrow-up"));
    assert.equal(icons.svg('x"><b>'), svg("x&quot;&gt;&lt;b&gt;"));
});

test("button is a square plain icon button named by aria-label and title", () => {
    assert.equal(icons.button("arrow-down", "Move Shoes down"),
        '<button type="button" class="admin-icon-button" aria-label="Move Shoes down" title="Move Shoes down">' + svg("arrow-down") + "</button>");
});

test("button escapes the label once and keeps the caller's attributes", () => {
    const html = icons.button("x", 'Remove "A&B" <i>', { kind: "danger", attrs: 'data-doc-remove data-id="7"', disabled: true });
    assert.equal(html, '<button type="button" class="admin-icon-button admin-button-danger" data-doc-remove data-id="7"' +
        ' aria-label="Remove &quot;A&amp;B&quot; &lt;i&gt;" title="Remove &quot;A&amp;B&quot; &lt;i&gt;" disabled>' + svg("x") + "</button>");
    assert.equal(html.replace(/<[^>]*>/g, ""), "", "no visible text");
});

test("only kind danger changes the colour; other kinds stay plain", () => {
    assert.match(icons.button("x", "Remove", { kind: "danger" }), /class="admin-icon-button admin-button-danger"/);
    assert.match(icons.button("plus", "Add", { kind: "primary" }), /class="admin-icon-button"/);
    assert.doesNotMatch(icons.button("plus", "Add", { disabled: false }), /disabled/);
});

test("group wraps buttons so neighbours keep a gap; nothing for no buttons", () => {
    assert.equal(icons.group("<button>a</button>"), '<span class="admin-icon-group"><button>a</button></span>');
    assert.equal(icons.group(""), "");
});

// PR-2159b: the grid header sort arrow.
test("sortMark is the sprite arrow, down when descending, hidden from screen readers", () => {
    const mark = (id) => '<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + id + '"></use></svg>';
    assert.equal(icons.sortMark(true), mark("arrow-down"));
    assert.equal(icons.sortMark(false), mark("arrow-up"));
    assert.equal(icons.sortMark(undefined), mark("arrow-up"));
});
