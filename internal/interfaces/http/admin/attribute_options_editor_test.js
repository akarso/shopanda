// PR-1948b: attribute option rows editor.
const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");

require(path.join(__dirname, "dist/admin_icon_button.js"));
const ed = require(path.join(__dirname, "dist/attribute_options_editor.js"));

const loaded = [
    "vinyl",
    { value: "books, magazines", label: "Books", labels: { pl: "Książki", "de-AT": "Bücher" } },
    { value: "film", labels: null },
];

test("rows come from option objects and old strings", () => {
    assert.deepEqual(ed.rowsFromOptions(loaded), [
        { value: "vinyl", label: "", labels: {} },
        { value: "books, magazines", label: "Books", labels: { pl: "Książki", "de-AT": "Bücher" } },
        { value: "film", label: "", labels: {} },
    ]);
    assert.deepEqual(ed.rowsFromOptions(null), []);
    assert.deepEqual(ed.rowsFromOptions([{ label: "x", labels: { pl: null } }]), [{ value: "", label: "x", labels: { pl: "" } }]);
    assert.deepEqual(ed.rowsFromOptions([{ value: "a", labels: "pl" }]), [{ value: "a", label: "", labels: {} }]);
});

test("move and remove keep the other rows", () => {
    const rows = ed.rowsFromOptions(["a", "b", "c"]);
    assert.deepEqual(ed.moveRow(rows, 0, 1).map((r) => r.value), ["b", "a", "c"]);
    assert.deepEqual(ed.moveRow(rows, 2, -1).map((r) => r.value), ["a", "c", "b"]);
    assert.deepEqual(ed.moveRow(rows, 0, -1).map((r) => r.value), ["a", "b", "c"]);
    assert.deepEqual(ed.moveRow(rows, 2, 1).map((r) => r.value), ["a", "b", "c"]);
    assert.deepEqual(ed.moveRow(rows, -1, 1).map((r) => r.value), ["a", "b", "c"]);
    assert.deepEqual(ed.moveRow(rows, 3, -1).map((r) => r.value), ["a", "b", "c"]);
    assert.deepEqual(rows.map((r) => r.value), ["a", "b", "c"], "moveRow copies");
    assert.deepEqual(ed.removeRow(rows, 1).map((r) => r.value), ["a", "c"]);
    assert.equal(rows.length, 3, "removeRow copies");
});

test("body trims, drops blank rows and empty labels, keeps hidden languages", () => {
    const rows = ed.rowsFromOptions(loaded);
    rows[0].label = "  Vinyl ";
    rows[1].labels.pl = " ";
    rows.push({ value: "  ", label: " ", labels: { pl: "  " } });
    rows.push({ value: " cd ", label: "", labels: {} });
    assert.deepEqual(ed.optionsBody(rows), {
        ok: true,
        options: [
            { value: "vinyl", label: "Vinyl" },
            { value: "books, magazines", label: "Books", labels: { "de-AT": "Bücher" } },
            { value: "film" },
            { value: "cd" },
        ],
    });
    assert.deepEqual(ed.optionsBody([]), { ok: true, options: [] });
});

test("a duplicate value or a label without a value is refused", () => {
    const dup = ed.rowsFromOptions(["S", "M", " S "]);
    assert.deepEqual(ed.rowErrors(dup), { 2: "This value is already used." });
    assert.deepEqual(ed.optionsBody(dup), { ok: false, error: "Option 3: This value is already used.", errors: { 2: "This value is already used." } });
    const noValue = [{ value: " ", label: "Small", labels: {} }, { value: "", label: "", labels: { pl: "Mały" } }, { value: "", label: "", labels: {} }];
    assert.deepEqual(ed.rowErrors(noValue), { 0: "Enter a value.", 1: "Enter a value." });
    assert.deepEqual(ed.rowErrors(ed.rowsFromOptions(["hasOwnProperty", "constructor"])), {});
});

test("the table has a column per language and escapes text", () => {
    const rows = ed.rowsFromOptions([{ value: 'a"<b>', labels: { PL: "Ą & B" } }, "c"]);
    const html = ed.renderEditor(rows, ["pl", "en"], { 1: "This value is already used." });
    assert.match(html, /<th scope="col">Label pl<\/th><th scope="col">Label en<\/th>/);
    assert.match(html, /value="a&quot;&lt;b&gt;" aria-label="Option 1 value">/);
    assert.match(html, /data-lang="PL" data-row="0" value="Ą &amp; B" aria-label="Option 1 label pl" lang="pl"/, "the stored key spelling is kept");
    assert.match(html, /data-lang="en" data-row="0" value=""/);
    assert.match(html, /aria-label="Option 2 value" aria-invalid="true">.*This value is already used\./);
    assert.match(html, /data-opt-move="-1" data-row="0" aria-label="Move option 1 up" title="Move option 1 up" disabled>/);
    assert.match(html, /data-opt-move="1" data-row="1" aria-label="Move option 2 down" title="Move option 2 down" disabled>/);
    assert.doesNotMatch(html, /data-opt-move="1" data-row="0"[^>]*disabled/);
    assert.match(html, /class="admin-icon-button admin-button-danger" data-opt-remove data-row="1" aria-label="Remove option 2"/);
    assert.match(html, /data-opt-add aria-label="Add option" title="Add option"><svg [^>]*><use href="\/admin\/icons.svg#plus"><\/use><\/svg><\/button>$/);
    assert.doesNotMatch(html, /No options yet/);
    const none = ed.renderEditor([], ["pl"]);
    assert.match(none, /<td colspan="4">No options yet\.<\/td>/);
});

// fakeHost is enough of a DOM element for mount(): innerHTML, listeners,
// querySelector for focus, contains.
function fakeHost() {
    const listeners = {};
    const host = {
        innerHTML: "",
        focused: null,
        addEventListener(type, fn) {
            listeners[type] = fn;
        },
        querySelector(sel) {
            return { focus: () => { host.focused = sel; } };
        },
        contains: () => true,
        fire(type, target) {
            listeners[type]({ target });
        },
    };
    return host;
}

function input(attrs, value) {
    return { value, getAttribute: (k) => (k in attrs ? attrs[k] : null) };
}

function button(attrs) {
    const b = {
        getAttribute: (k) => (k in attrs ? attrs[k] : null),
        hasAttribute: (k) => k in attrs,
    };
    b.closest = () => b;
    return b;
}

test("mount edits, adds, moves and removes rows", () => {
    const host = fakeHost();
    const editor = ed.mount(host, { options: ["a", { value: "b", labels: { pl: "Be" } }], languages: ["pl"] });
    assert.match(host.innerHTML, /Label pl/);
    host.fire("input", input({ "data-opt-field": "label", "data-row": "0" }, "A"));
    host.fire("input", input({ "data-opt-field": "lang", "data-lang": "pl", "data-row": "0" }, "Aa"));
    host.fire("input", input({ "data-opt-field": "value", "data-row": "9" }, "ignored"));
    host.fire("input", input({ "data-row": "0" }, "ignored"));
    assert.deepEqual(editor.rows()[0], { value: "a", label: "A", labels: { pl: "Aa" } });

    host.fire("click", button({ "data-opt-add": "" }));
    assert.equal(editor.rows().length, 3);
    assert.equal(host.focused, '[data-opt-field="value"][data-row="2"]');
    host.fire("input", input({ "data-opt-field": "value", "data-row": "2" }, "c"));

    host.fire("click", button({ "data-opt-move": "1", "data-row": "0" }));
    assert.deepEqual(editor.rows().map((r) => r.value), ["b", "a", "c"]);
    assert.equal(host.focused, '[data-opt-move="1"][data-row="1"]');
    host.fire("click", button({ "data-opt-move": "-1", "data-row": "2" }));
    assert.deepEqual(editor.rows().map((r) => r.value), ["b", "c", "a"]);

    host.fire("click", button({ "data-opt-remove": "", "data-row": "0" }));
    assert.deepEqual(editor.rows().map((r) => r.value), ["c", "a"]);
    assert.equal(host.focused, "[data-opt-add]");

    assert.deepEqual(editor.body(), { ok: true, options: [{ value: "c" }, { value: "a", label: "A", labels: { pl: "Aa" } }] });
});

test("mount shows row errors from body and clears them on change", () => {
    const host = fakeHost();
    const editor = ed.mount(host, { options: ["S", "S"] });
    assert.doesNotMatch(host.innerHTML, /already used/);
    const built = editor.body();
    assert.equal(built.ok, false);
    assert.match(host.innerHTML, /aria-invalid="true">.*This value is already used\./);
    host.fire("click", button({ "data-opt-add": "" }));
    assert.doesNotMatch(host.innerHTML, /already used/);
    host.fire("click", button({}));
    host.fire("click", { closest: () => null });
    host.contains = () => false;
    host.fire("click", button({ "data-opt-add": "" }));
    assert.equal(editor.rows().length, 3, "a button outside the editor is ignored");
    host.contains = () => true;
    host.fire("click", button({ "data-opt-add": "" }));
    host.fire("input", input({ "data-opt-field": "value", "data-row": "3" }, "S"));
    editor.body();
    assert.match(host.innerHTML, /already used/);
    host.fire("click", button({ "data-opt-remove": "", "data-row": "2" }));
    assert.doesNotMatch(host.innerHTML, /already used/, "remove clears row errors");
    assert.equal(editor.rows().length, 3);
});

test("mount without options or languages", () => {
    const host = fakeHost();
    const editor = ed.mount(host);
    assert.match(host.innerHTML, /<td colspan="3">No options yet\./);
    ed.mount(host, { languages: "pl" });
    assert.doesNotMatch(host.innerHTML, /Label/);
    assert.deepEqual(editor.body(), { ok: true, options: [] });
});

// PR-2159: option rows use the admin icon button, in one group per row.
test("option rows use the admin icon buttons from the sprite", () => {
    const html = ed.renderEditor(ed.rowsFromOptions(["a", "b"]), []);
    const icon = (id) => '<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + id + '"></use></svg>';
    assert.ok(html.includes('<td class="attribute-option-actions"><span class="admin-icon-group">' +
        '<button type="button" class="admin-icon-button" data-opt-move="-1" data-row="0" aria-label="Move option 1 up" title="Move option 1 up" disabled>' + icon("arrow-up") + "</button>" +
        '<button type="button" class="admin-icon-button" data-opt-move="1" data-row="0" aria-label="Move option 1 down" title="Move option 1 down">' + icon("arrow-down") + "</button>" +
        '<button type="button" class="admin-icon-button admin-button-danger" data-opt-remove data-row="0" aria-label="Remove option 1" title="Remove option 1">' + icon("x") + "</button></span></td>"), html);
    assert.match(html, /data-opt-move="1" data-row="1" aria-label="Move option 2 down" title="Move option 2 down" disabled>/);
    assert.doesNotMatch(html, /data-opt-move="-1" data-row="1"[^>]*disabled/);
    assert.ok(html.endsWith('<button type="button" class="admin-icon-button" data-opt-add aria-label="Add option" title="Add option">' + icon("plus") + "</button>"), html);
});

test("a language named like an object property shows its own label only", () => {
    const html = ed.renderEditor(ed.rowsFromOptions(["a"]), ["toString"]);
    assert.match(html, /data-lang="toString" data-row="0" value=""/);
});

// PR-1957: extension enum fields keep values and labels side by side.
test("enum validation becomes editor options and back", () => {
    const validation = {
        options: ["red", "gold, matte", "none", "__proto__"],
        option_labels: { red: { label: "Red", labels: { pl: "Czerwony" } }, none: { labels: { pl: "Brak" } } },
    };
    const options = ed.optionsFromEnum(validation);
    assert.deepEqual(options, [
        { value: "red", label: "Red", labels: { pl: "Czerwony" } },
        { value: "gold, matte", label: "", labels: null },
        { value: "none", label: "", labels: { pl: "Brak" } },
        { value: "__proto__", label: "", labels: null },
    ]);
    assert.deepEqual(ed.rowsFromOptions(options)[0], { value: "red", label: "Red", labels: { pl: "Czerwony" } });
    assert.deepEqual(ed.optionsFromEnum(null), []);
    assert.deepEqual(ed.optionsFromEnum({ options: ["a"], option_labels: "x" }), [{ value: "a", label: "", labels: null }]);
    assert.deepEqual(ed.optionsFromEnum({ options: ["a"], option_labels: { a: null } }), [{ value: "a", label: "", labels: null }]);

    const built = ed.optionsBody(ed.rowsFromOptions(options));
    assert.ok(built.ok);
    const back = ed.enumFromOptions(built.options);
    assert.deepEqual(back.options, ["red", "gold, matte", "none", "__proto__"]);
    assert.deepEqual(JSON.parse(JSON.stringify(back.option_labels)), {
        red: { label: "Red", labels: { pl: "Czerwony" } },
        none: { labels: { pl: "Brak" } },
    });
    const json = (v) => JSON.parse(JSON.stringify(v));
    assert.deepEqual(json(ed.enumFromOptions([{ value: "x", label: "X" }])), { options: ["x"], option_labels: { x: { label: "X" } } });
    assert.deepEqual(json(ed.enumFromOptions([])), { options: [], option_labels: {} });
    assert.equal(JSON.stringify(ed.enumFromOptions([{ value: "__proto__", label: "Proto" }]).option_labels), '{"__proto__":{"label":"Proto"}}');
});
