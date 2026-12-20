"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");
require("./dist/admin_icon_button.js");
const ui = require("./dist/product_documents_section.js");

const doc = (id, extra) => Object.assign({ asset_id: id, filename: id + ".pdf", url: "/media/uploads/" + id + ".pdf", size: 2048, title: "", titles: {} }, extra || {});

test("storeLanguages lists primary and extra languages once, in store order", () => {
    assert.deepEqual(ui.storeLanguages([
        { language: "pl", extra_languages: ["en", "de"] },
        { language: "en", extra_languages: ["cs"] },
        { language: "", extra_languages: null },
    ]), ["pl", "en", "de", "cs"]);
    assert.deepEqual(ui.storeLanguages(null), []);
});

test("addDocument takes a picked asset; skips repeats, blanks and a full list", () => {
    const one = ui.addDocument([], { id: "a1", filename: "Manual.pdf", url: "/m/a1.pdf", size: 10, mime_type: "application/pdf" });
    assert.deepEqual(one, [{ asset_id: "a1", filename: "Manual.pdf", url: "/m/a1.pdf", size: 10, title: "", titles: {} }]);
    assert.equal(ui.addDocument(one, { id: "a1" }), one);
    assert.equal(ui.addDocument(one, {}), one);
    const full = Array.from({ length: ui.MAX_DOCUMENTS }, (_, i) => doc("d" + i));
    assert.equal(ui.addDocument(full, { id: "new" }), full);
    assert.equal(ui.addDocument(full.slice(1), { id: "new" }).length, ui.MAX_DOCUMENTS);
});

test("moveDocument and removeDocument keep order", () => {
    const list = [doc("a"), doc("b"), doc("c")];
    assert.deepEqual(ui.moveDocument(list, "b", -1).map((d) => d.asset_id), ["b", "a", "c"]);
    assert.deepEqual(ui.moveDocument(list, "b", 1).map((d) => d.asset_id), ["a", "c", "b"]);
    assert.deepEqual(ui.moveDocument(list, "a", -1).map((d) => d.asset_id), ["a", "b", "c"]);
    assert.deepEqual(ui.moveDocument(list, "c", 1).map((d) => d.asset_id), ["a", "b", "c"]);
    assert.deepEqual(ui.moveDocument(list, "zz", 1).map((d) => d.asset_id), ["a", "b", "c"]);
    assert.deepEqual(ui.removeDocument(list, "b").map((d) => d.asset_id), ["a", "c"]);
    assert.deepEqual(list.map((d) => d.asset_id), ["a", "b", "c"], "inputs unchanged");
});

test("payloadFrom trims titles and keeps only filled-in languages", () => {
    assert.deepEqual(ui.payloadFrom([doc("a", { title: "  Manual ", titles: { pl: " Instrukcja ", de: "  ", en: "" } }), doc("b")]), {
        documents: [
            { asset_id: "a", title: "Manual", titles: { pl: "Instrukcja" } },
            { asset_id: "b", title: "", titles: {} },
        ],
    });
    assert.deepEqual(ui.payloadFrom(null), { documents: [] });
});

test("sizeText shows KB below 1 MB, at least 1 KB, else MB", () => {
    assert.equal(ui.sizeText(0), "");
    assert.equal(ui.sizeText(100), "1 KB");
    assert.equal(ui.sizeText(250 * 1024), "250 KB");
    assert.equal(ui.sizeText(1024 * 1024), "1 MB");
    assert.equal(ui.sizeText(1.25 * 1024 * 1024), "1.3 MB");
});

test("rowFrom reads an API document or a picked asset", () => {
    assert.deepEqual(ui.rowFrom({ asset_id: "a", filename: "f.pdf", url: "/u", size: "5", title: "T", titles: { pl: "P", de: null } }),
        { asset_id: "a", filename: "f.pdf", url: "/u", size: 5, title: "T", titles: { pl: "P", de: "" } });
    assert.deepEqual(ui.rowFrom(null), { asset_id: "", filename: "", url: "", size: 0, title: "", titles: {} });
});

test("sectionHTML escapes, shows language titles only with several languages, and hides controls without write access", () => {
    const list = [doc("a", { filename: "<b>.pdf", title: "x\"y" }), doc("b", { url: "", titles: { pl: "P" } })];
    const one = ui.sectionHTML({ list, canWrite: true, languages: ["en"] });
    assert.match(one, /&lt;b&gt;\.pdf/);
    assert.match(one, /value="x&quot;y"/);
    assert.match(one, /placeholder="&lt;b&gt;\.pdf"/);
    assert.match(one, /no longer a public PDF/);
    assert.doesNotMatch(one, /Title per language/);
    assert.doesNotMatch(one, /a title per language is used/);
    assert.match(one, /data-doc-move="-1" data-id="a"[^>]* disabled>/);
    assert.match(one, /data-doc-move="1" data-id="b"[^>]* disabled>/);
    assert.doesNotMatch(one, /data-doc-move="1" data-id="a"[^>]* disabled>/);
    // PR-2159: moves and Remove are admin icon buttons in one group; the name
    // is escaped once in aria-label and title.
    const icon = (id) => '<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + id + '"></use></svg>';
    assert.ok(one.includes('<div class="product-documents__actions"><span class="admin-icon-group">' +
        '<button type="button" class="admin-icon-button" data-doc-move="-1" data-id="a" aria-label="Move &lt;b&gt;.pdf up" title="Move &lt;b&gt;.pdf up" disabled>' + icon("arrow-up") + "</button>" +
        '<button type="button" class="admin-icon-button" data-doc-move="1" data-id="a" aria-label="Move &lt;b&gt;.pdf down" title="Move &lt;b&gt;.pdf down">' + icon("arrow-down") + "</button>" +
        '<button type="button" class="admin-icon-button admin-button-danger" data-doc-remove data-id="a" aria-label="Remove &lt;b&gt;.pdf" title="Remove &lt;b&gt;.pdf">' + icon("x") + "</button></span></div>"), one);
    assert.doesNotMatch(one, /[↑↓×]/);
    assert.match(one, /data-documents-add>/);
    assert.match(one, /<a href="\/media\/uploads\/a\.pdf" target="_blank" rel="noopener">/);
    assert.match(one, /2 KB/);

    const many = ui.sectionHTML({ list, canWrite: true, languages: ["en", "pl"] });
    assert.match(many, /a title per language is used in that language/);
    assert.equal((many.match(/<details>/g) || []).length, 1, "row a has no language title: closed");
    assert.equal((many.match(/<details open>/g) || []).length, 1, "row b has one: open");
    assert.match(many, /data-doc-title-lang="pl" data-id="b" maxlength="200" value="P"/);

    const ro = ui.sectionHTML({ list, canWrite: false, languages: ["en", "pl"] });
    assert.doesNotMatch(ro, /data-documents-save|data-documents-add|data-doc-move|data-doc-remove/);
    assert.match(ro, /value="x&quot;y" readonly/);

    const full = ui.sectionHTML({ list: Array.from({ length: ui.MAX_DOCUMENTS }, (_, i) => doc("d" + i)), canWrite: true, languages: [] });
    assert.match(full, /data-documents-add disabled/);
    assert.match(ui.sectionHTML({ list: [], canWrite: true, languages: [] }), /None yet\./);
});

function fakeAPI(answers) {
    const calls = [];
    return {
        calls,
        api(url, init) {
            calls.push({ url, init });
            const next = answers.shift();
            return next instanceof Error ? Promise.reject(next) : Promise.resolve(next);
        },
    };
}

function input(el, value) {
    el.value = value;
    el.dispatchEvent({ type: "input" });
}

function inRow(host, id, sel) {
    return host.querySelector('[data-document-id="' + id + '"]').querySelector(sel);
}

function click(el) {
    return el.listeners.click[0]({ type: "click" });
}

test("bindDocumentsSection loads, edits, reorders, adds and saves the whole list", async () => {
    installPickerDOM();
    const host = document.createElement("div");
    const saved = { data: { documents: [doc("b", { title: "B" }), doc("n")] } };
    const fake = fakeAPI([{ data: { documents: [doc("a"), doc("b")] } }, saved]);
    let picked;
    const done = ui.bindDocumentsSection(host, {
        productID: "p/1", api: fake.api, canWrite: true, languages: ["en", "pl"],
        pickFile(cb) { picked = cb; },
    });
    assert.match(host.innerHTML, /Loading documents/);
    await done;
    assert.equal(fake.calls[0].url, "/admin/products/p%2F1/documents");
    input(inRow(host, "b", "[data-doc-title]"), "B");
    input(inRow(host, "b", '[data-doc-title-lang="pl"]'), "Instrukcja");
    click(inRow(host, "b", '[data-doc-move="-1"]'));
    click(inRow(host, "a", "[data-doc-remove]"));
    click(host.querySelector("[data-documents-add]"));
    picked({ id: "n", filename: "n.pdf", url: "/m/n.pdf", size: 1 });
    assert.ok(host.querySelector('[data-document-id="n"]'));
    assert.equal(inRow(host, "b", "[data-doc-title]").value, "B", "a re-render keeps typed titles");
    const save = host.querySelector("[data-documents-save]");
    await click(save);
    assert.equal(fake.calls[1].init.method, "PUT");
    assert.deepEqual(JSON.parse(fake.calls[1].init.body), {
        documents: [
            { asset_id: "b", title: "B", titles: { pl: "Instrukcja" } },
            { asset_id: "n", title: "", titles: {} },
        ],
    });
    assert.match(host.querySelector("[data-documents-msg]").innerHTML, /role="status">Documents saved\./);
});

test("bindDocumentsSection shows load and save errors", async () => {
    installPickerDOM();
    const host = document.createElement("div");
    const fake = fakeAPI([{ error: { message: "product not found" } }]);
    await ui.bindDocumentsSection(host, { productID: "p1", api: fake.api, canWrite: true });
    assert.match(host.querySelector("[data-documents-msg]").innerHTML, /role="alert">product not found/);

    const host2 = document.createElement("div");
    const fake2 = fakeAPI([{ data: { documents: [doc("a")] } }, { error: { message: "not a public PDF in the media library: a" } }, new Error("")]);
    await ui.bindDocumentsSection(host2, { productID: "p1", api: fake2.api, canWrite: true });
    const save = host2.querySelector("[data-documents-save]");
    await click(save);
    assert.match(host2.querySelector("[data-documents-msg]").innerHTML, /role="alert">not a public PDF in the media library: a/);
    assert.equal(save.disabled, false);
    await click(save);
    assert.match(host2.querySelector("[data-documents-msg]").innerHTML, /Failed to save documents\./);

    const host3 = document.createElement("div");
    await ui.bindDocumentsSection(host3, { productID: "p1", api: fakeAPI([new Error("")]).api });
    assert.match(host3.querySelector("[data-documents-msg]").innerHTML, /Failed to load documents\./);
    assert.equal(host3.querySelector("[data-documents-save]"), null, "read-only without canWrite");
    assert.equal(ui.bindDocumentsSection(null, { productID: "p1", api: () => {} }), null);
    assert.equal(ui.bindDocumentsSection(host3, { api: () => {} }), null);
    assert.equal(ui.bindDocumentsSection(host3, { productID: "p1" }), null);
    await waitFor(() => true);
});

test("Save is disabled while the request runs; Add without a picker does nothing", async () => {
    installPickerDOM();
    const host = document.createElement("div");
    let finish;
    const calls = [];
    const api = (url, init) => {
        calls.push(init);
        if (!init) {
            return Promise.resolve({ data: { documents: [doc("a")] } });
        }
        return new Promise((resolve) => { finish = resolve; });
    };
    await ui.bindDocumentsSection(host, { productID: "p1", api, canWrite: true });
    assert.equal(host.querySelector("[data-documents-add]").listeners.click, undefined, "no picker: no Add handler");
    const save = host.querySelector("[data-documents-save]");
    const pending = click(save);
    assert.equal(save.disabled, true);
    finish({ data: { documents: [] } });
    await pending;
    assert.equal(calls.length, 2);
});
