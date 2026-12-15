"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/wording_admin_ui.js");

const messages = [
    { msgid: "Add to cart", plural: false, translated: true, pack: { text: "Dodaj do koszyka" }, override: { text: "Kup teraz" } },
    { msgid: "Hello, {name}", plural: false, translated: false, pack: { text: "Hello, {name}" }, override: null },
    { msgid: "{count} item", plural: true, translated: true, pack: { forms: { one: "{count} produkt", few: "{count} produkty", many: "{count} produktów", other: "{count} produktu" } }, override: null }
];

test("filterMessages matches msgid, pack and override text, ignoring case", function () {
    assert.deepEqual(ui.filterMessages(messages, "KUP", "all").map(function (m) { return m.msgid; }), ["Add to cart"]);
    assert.deepEqual(ui.filterMessages(messages, "produkty", "all").map(function (m) { return m.msgid; }), ["{count} item"]);
    assert.equal(ui.filterMessages(messages, "", "all").length, 3);
    assert.deepEqual(ui.filterMessages(messages, "", "overridden").map(function (m) { return m.msgid; }), ["Add to cart"]);
    assert.deepEqual(ui.filterMessages(messages, "", "untranslated").map(function (m) { return m.msgid; }), ["Hello, {name}"]);
});

test("pageSlice clamps the page and counts pages", function () {
    var list = [];
    for (var i = 0; i < 120; i++) {
        list.push(i);
    }
    var p = ui.pageSlice(list, 3, 50);
    assert.equal(p.page, 3);
    assert.equal(p.pages, 3);
    assert.deepEqual(p.items, list.slice(100));
    assert.equal(ui.pageSlice(list, 9, 50).page, 3);
    assert.equal(ui.pageSlice(list, 0, 50).page, 1);
    var empty = ui.pageSlice([], 1, 50);
    assert.equal(empty.pages, 1);
    assert.deepEqual(empty.items, []);
});

test("putBody sends text for a plain msgid and every form for a plural one", function () {
    assert.deepEqual(ui.putBody(messages[0], { text: "  Kup  " }, []), { ok: true, body: { msgid: "Add to cart", text: "Kup" } });
    assert.equal(ui.putBody(messages[0], { text: " " }, []).ok, false);
    var forms = ["one", "few", "many", "other"];
    var res = ui.putBody(messages[2], { one: "a", few: "b", many: "c", other: "d" }, forms);
    assert.deepEqual(res, { ok: true, body: { msgid: "{count} item", forms: { one: "a", few: "b", many: "c", other: "d" } } });
    var missing = ui.putBody(messages[2], { one: "a", few: "", many: "c", other: "d" }, forms);
    assert.equal(missing.ok, false);
    assert.match(missing.error, /few/);
});

test("rowHTML escapes texts and shows one field per plural form", function () {
    var evil = { msgid: '"><img src=x onerror=alert(1)>', plural: false, translated: false, pack: { text: "<b>x</b>" }, override: { text: '"><script>' } };
    var html = ui.rowHTML(evil, 0, [], true);
    assert.doesNotMatch(html, /<img|<script|<b>/);
    assert.match(html, /&lt;b&gt;x&lt;\/b&gt;/);
    assert.match(html, /value="&quot;&gt;&lt;script&gt;"/);

    var plural = ui.rowHTML(messages[2], 2, ["one", "few", "many", "other"], true);
    ["one", "few", "many", "other"].forEach(function (f) {
        assert.match(plural, new RegExp('data-form="' + f + '"'));
    });
    assert.match(plural, /data-index="2"/);
    assert.match(plural, /Save/);
    assert.doesNotMatch(plural, /Reset/, "no override, nothing to reset");

    var overridden = ui.rowHTML(messages[0], 0, [], true);
    assert.match(overridden, /Reset/);
    assert.match(overridden, /value="Kup teraz"/);

    var readOnly = ui.rowHTML(messages[0], 0, [], false);
    assert.doesNotMatch(readOnly, /<input|<button/);
    assert.match(readOnly, /Kup teraz/);
});

test("packText marks untranslated texts and lists plural forms", function () {
    assert.equal(ui.packText(messages[0]), "Dodaj do koszyka");
    assert.equal(ui.packText(messages[1]), "Hello, {name} (English)");
    assert.equal(ui.packText(messages[2]), "one: {count} produkt · few: {count} produkty · many: {count} produktów · other: {count} produktu");
});
