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

test("pickCandidates keeps server results except self and listed, up to 20", () => {
    const results = [row("main"), row("a"), row("c"), row("d")];
    assert.deepEqual(ui.pickCandidates(results, "main", [row("c")]).map((r) => r.id), ["a", "d"]);
    const many = Array.from({ length: 41 }, (_, i) => row("p" + i));
    assert.equal(ui.pickCandidates(many, "main", []).length, 20);
    assert.deepEqual(ui.pickCandidates(null, "main", []), []);
});

test("searchURL asks the server with the trimmed, encoded text", () => {
    assert.equal(ui.searchURL("  Boot & Co "), "/admin/products?q=Boot%20%26%20Co&limit=41");
});

const tick = () => new Promise((r) => setTimeout(r, 5));

test("createSearch: empty text clears without a request; text asks the server", async () => {
    const calls = [];
    const changes = [];
    const s = ui.createSearch({
        api: (url) => { calls.push(url); return Promise.resolve({ data: { products: [{ ID: "a", Name: "Alpine Boot", Slug: "alpine" }] } }); },
        debounceMs: 0,
        onChange: (kind) => changes.push(kind)
    });
    s.set("upsell", "   ");
    await tick();
    assert.equal(calls.length, 0);
    assert.deepEqual(s.results("upsell"), []);
    assert.equal(s.status("upsell"), "");

    s.set("upsell", "boot");
    assert.equal(s.status("upsell"), "searching");
    await tick();
    assert.deepEqual(calls, ["/admin/products?q=boot&limit=41"]);
    assert.deepEqual(s.results("upsell").map((r) => r.name), ["Alpine Boot"]);
    assert.equal(s.status("upsell"), "");
    assert.ok(changes.includes("upsell"));
    assert.deepEqual(s.results("cross_sell"), [], "kinds are separate");
});

test("createSearch: a late answer to an older text is ignored", async () => {
    const pending = [];
    const s = ui.createSearch({
        api: (url) => new Promise((resolve) => pending.push({ url, resolve })),
        debounceMs: 0,
        onChange() {}
    });
    s.set("upsell", "bo");
    await tick();
    s.set("upsell", "boot");
    await tick();
    assert.equal(pending.length, 2);
    pending[1].resolve({ data: { products: [{ id: "new", name: "Boot" }] } });
    await tick();
    pending[0].resolve({ data: { products: [{ id: "old", name: "Bob" }] } });
    await tick();
    assert.deepEqual(s.results("upsell").map((r) => r.id), ["new"]);
});

test("createSearch: no match and failures are reported, not thrown", async () => {
    let reply = () => Promise.resolve({ data: { products: [] } });
    const s = ui.createSearch({ api: () => reply(), debounceMs: 0, onChange() {} });
    s.set("upsell", "zzz");
    await tick();
    assert.equal(s.status("upsell"), "none");

    reply = () => Promise.resolve({ error: { code: "validation", message: "q must be at most 100 characters" } });
    s.set("upsell", "zzzz");
    await tick();
    assert.equal(s.status("upsell"), "error");
    assert.equal(s.error("upsell"), "q must be at most 100 characters");

    reply = () => Promise.reject(new TypeError("Failed to fetch"));
    s.set("upsell", "zzzzz");
    await tick();
    assert.equal(s.status("upsell"), "error");
    assert.deepEqual(s.results("upsell"), []);
});

test("createSearch: only the last text within the wait is sent", async () => {
    const calls = [];
    const s = ui.createSearch({ api: (url) => { calls.push(url); return Promise.resolve({ data: { products: [] } }); }, debounceMs: 20, onChange() {} });
    s.set("upsell", "b");
    s.set("upsell", "bo");
    s.set("upsell", "boo");
    await new Promise((r) => setTimeout(r, 60));
    assert.deepEqual(calls, ["/admin/products?q=boo&limit=41"]);
});

test("sectionHTML shows search state and server results", () => {
    const state = {
        productID: "main", canWrite: true,
        lists: { upsell: [row("c")], cross_sell: [] },
        search: { upsell: "boot", cross_sell: "x" },
        results: { upsell: [row("main"), row("a", "Alpine Boot"), row("c")], cross_sell: [] },
        status: { upsell: "", cross_sell: "none" }, errors: {}
    };
    const html = ui.sectionHTML(state);
    assert.match(html, /data-relation-add data-kind="upsell" data-id="a"/);
    assert.doesNotMatch(html, /data-relation-add data-kind="upsell" data-id="(main|c)"/);
    assert.match(html, /placeholder="Name, slug or SKU"/);
    assert.match(html, /No products match\./);
    state.status.upsell = "searching";
    assert.match(ui.sectionHTML(state), /Searching…/);
    state.status.upsell = "error";
    state.errors = { upsell: "<x>" };
    assert.match(ui.sectionHTML(state), /role="alert"[^>]*>&lt;x&gt;/);
});

test("payloadFrom sends both kinds as id lists", () => {
    const state = { lists: { upsell: [row("a"), row("b")], cross_sell: [] } };
    assert.deepEqual(ui.payloadFrom(state), { upsell: ["a", "b"], cross_sell: [] });
});

test("sectionHTML escapes names and hides controls without write access", () => {
    const state = {
        productID: "main", canWrite: false,
        lists: { upsell: [row("a", "<b>Bold</b>")], cross_sell: [] },
        search: { upsell: "", cross_sell: "" }, results: {}, status: {}, errors: {}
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
