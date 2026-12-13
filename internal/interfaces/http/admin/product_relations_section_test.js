"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/product_relations_section.js");

const row = (id, name) => ({ id, name: name || id, slug: id + "-slug", status: "active" });

test("addRelated skips self, repeats and a full list", () => {
    let list = ui.addRelated([], row("a"), "main");
    list = ui.addRelated(list, row("a"), "main");
    list = ui.addRelated(list, row("main"), "main");
    assert.deepEqual(list.map((r) => r.id), ["a"]);
    let full = [];
    for (let i = 0; i < ui.MAX_RELATED; i++) {
        full = ui.addRelated(full, row("p" + i), "main");
    }
    assert.equal(ui.addRelated(full, row("extra"), "main").length, ui.MAX_RELATED);
});

test("moveRelated and removeRelated keep order", () => {
    const list = [row("a"), row("b"), row("c")];
    assert.deepEqual(ui.moveRelated(list, "c", -1).map((r) => r.id), ["a", "c", "b"]);
    assert.deepEqual(ui.moveRelated(list, "a", -1).map((r) => r.id), ["a", "b", "c"]);
    assert.deepEqual(ui.removeRelated(list, "b").map((r) => r.id), ["a", "c"]);
    assert.deepEqual(list.map((r) => r.id), ["a", "b", "c"], "input not mutated");
});

test("searchCandidates matches name or slug, not self or listed", () => {
    const products = [row("main", "Main Boot"), row("a", "Alpine Boot"), row("b", "Beach Sandal"), row("c", "City Boot")];
    const got = ui.searchCandidates(products, "boot", "main", [row("c")]);
    assert.deepEqual(got.map((r) => r.id), ["a"]);
    assert.deepEqual(ui.searchCandidates(products, "  ", "main", []), []);
    assert.deepEqual(ui.searchCandidates(products, "b-slug", "main", []).map((r) => r.id), ["b"]);
});

test("payloadFrom sends both kinds as id lists", () => {
    const state = { lists: { upsell: [row("a"), row("b")], cross_sell: [] } };
    assert.deepEqual(ui.payloadFrom(state), { upsell: ["a", "b"], cross_sell: [] });
});

test("sectionHTML escapes names and hides controls without write access", () => {
    const state = {
        productID: "main", canWrite: false,
        lists: { upsell: [row("a", "<b>Bold</b>")], cross_sell: [] },
        search: { upsell: "", cross_sell: "" }, products: []
    };
    const html = ui.sectionHTML(state);
    assert.ok(html.includes("&lt;b&gt;Bold&lt;/b&gt;"));
    assert.ok(!html.includes("data-relations-save"));
    assert.ok(!html.includes("data-relation-remove"));
    state.canWrite = true;
    const writable = ui.sectionHTML(state);
    assert.ok(writable.includes("data-relations-save"));
    assert.ok(writable.includes('data-relation-move="1"'));
});
