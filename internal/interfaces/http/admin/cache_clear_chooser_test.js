"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("fs");
const path = require("path");
const chooser = require("./dist/cache_clear_chooser.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const CATALOG = {
    tags: [
        { code: "product", label: "Product", description: "Pages showing one product.", prefix: "product:", picker: "product" },
        { code: "category", label: "Category", description: "Pages showing one category.", prefix: "category:", picker: "category" },
        { code: "page", label: "Content page", description: "One page.", prefix: "page:", picker: "page" },
        { code: "cms", label: "Content block", description: "Blocks.", prefix: "cms:", picker: "content_block" },
        { code: "branding", label: "Site identity", description: "Branding.", prefix: "branding:", picker: "store" },
        { code: "lang", label: "Language", description: "One language.", prefix: "lang:", picker: "language", lower_case_id: true },
        { code: "listing", label: "Listings <and> search", description: "Listings & search.", value: "fpc:listing" }
    ],
    prefixes: [
        { code: "pages", label: "Full pages", description: "Every page.", value: "fpc:v1:" },
        { code: "product", label: "Product entries", description: "Plugin entries.", prefix: "product:", suffix: ":", picker: "product" }
    ]
};

test("buildValue: a fixed value, or prefix + id + suffix, the id trimmed and lower-cased when asked", () => {
    assert.equal(chooser.buildValue(CATALOG.tags[6], "x"), "fpc:listing");
    assert.equal(chooser.buildValue({ value: undefined }, "x"), "");
    assert.equal(chooser.buildValue(CATALOG.tags[0], " p1 "), "product:p1");
    assert.equal(chooser.buildValue(CATALOG.tags[0], " "), "");
    assert.equal(chooser.buildValue(CATALOG.tags[0], null), "");
    assert.equal(chooser.buildValue(CATALOG.tags[0], "AbC"), "product:AbC", "ids keep their case");
    assert.equal(chooser.buildValue(CATALOG.tags[5], "PL-pl"), "lang:pl-pl");
    assert.equal(chooser.buildValue(CATALOG.prefixes[1], "p1"), "product:p1:");
    assert.equal(chooser.buildValue({ picker: "product" }, "p1"), "p1");
});

// The Go wrapper writes the server catalog and its builds; the JS builds
// must match them.
test("buildValue matches the server catalog", { skip: !process.env.CACHE_CATALOG_FIXTURE }, () => {
    const fixture = JSON.parse(fs.readFileSync(process.env.CACHE_CATALOG_FIXTURE, "utf8"));
    assert.ok(fixture.builds.length > 10);
    fixture.builds.forEach((b) => {
        assert.equal(chooser.buildValue(b.entry, b.id), b.want, b.entry.code + " " + JSON.stringify(b.id));
    });
});

test("searchURLs, searchItems and listItems", () => {
    assert.deepEqual(chooser.searchURLs("product", "a&b"), ["/admin/products?offset=0&limit=10&name=a%26b", "/admin/products?offset=0&limit=10&sku=a%26b"]);
    assert.deepEqual(chooser.searchURLs("page", "ab"), ["/admin/pages?offset=0&limit=10&title=ab"]);
    assert.deepEqual(chooser.searchURLs("content_block", "ab"), ["/admin/content-blocks?offset=0&limit=10&title=ab"]);
    assert.deepEqual(chooser.searchItems("product", { products: [{ id: "p1", name: "Mug", skus: ["M-1", "M-2"] }, { ID: "p2", Name: "Cup" }, { id: "p3", skus: [] }, null, { name: "no id" }] }),
        [{ id: "p1", label: "Mug (M-1, M-2)" }, { id: "p2", label: "Cup" }, { id: "p3", label: "p3" }]);
    assert.deepEqual(chooser.searchItems("page", { pages: [{ id: "g1", title: "About", slug: "about" }, { id: "g2", slug: "" }, { id: "g3", title: "T" }] }),
        [{ id: "g1", label: "About (/about)" }, { id: "g2", label: "g2" }, { id: "g3", label: "T" }]);
    assert.deepEqual(chooser.searchItems("content_block", { blocks: [{ id: "b1", title: "Hero", slug: "x" }, { id: "b2" }] }), [{ id: "b1", label: "Hero" }, { id: "b2", label: "b2" }]);
    assert.equal(chooser.searchItems("product", { pages: [] }), null);
    assert.equal(chooser.searchItems("page", null), null);
    assert.equal(chooser.searchItems("content_block", { blocks: "x" }), null);

    assert.deepEqual(chooser.listItems("category", { categories: [{ id: "c1", name: "Kitchen", children: [{ id: "c2", name: "Mugs", children: [{ ID: "c3", Name: "Big" }] }, { name: "no id", children: [{ id: "c4" }] }] }, null] }),
        [{ id: "c1", label: "Kitchen" }, { id: "c2", label: "— Mugs" }, { id: "c3", label: "— — Big" }, { id: "c4", label: "— — c4" }]);
    assert.equal(chooser.listItems("category", { categories: null }), null);
    const stores = { stores: [{ ID: "s1", Name: "EU", Code: "eu", Language: "PL", ExtraLanguages: ["en", " de-AT ", ""] }, { id: "s2", code: "us", language: "en", extra_languages: null }, { Name: "no id" }, null, { ID: "s3" }] };
    assert.deepEqual(chooser.listItems("store", stores), [{ id: "s1", label: "EU (eu)" }, { id: "s2", label: "us (us)" }, { id: "s3", label: "s3" }]);
    assert.deepEqual(chooser.listItems("language", stores), [{ id: "de-at", label: "de-at" }, { id: "en", label: "en" }, { id: "pl", label: "pl" }]);
    assert.equal(chooser.listItems("store", {}), null);
    assert.deepEqual(chooser.listItems("language", { stores: [{ Language: "pl", ExtraLanguages: "en" }] }), [{ id: "pl", label: "pl" }], "extra languages that are not a list are ignored");
    assert.equal(chooser.listItems("language", null), null);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        catalog: { data: CATALOG },
        counts: {},
        keys: {},
        answers: {
            "/admin/categories": { data: { categories: [{ id: "c1", name: "Kitchen", children: [{ id: "c2", name: "Mugs" }] }] } },
            "/admin/stores": { data: { stores: [{ ID: "s1", Name: "EU", Code: "eu", Language: "pl", ExtraLanguages: ["en"] }] } }
        },
        api: async (url) => {
            calls.push(url);
            if (url === "/admin/cache/catalog") {
                return fake.catalog;
            }
            if (url.startsWith("/admin/cache/count?")) {
                return url in fake.counts ? fake.counts[url] : { data: { known: true, count: 2 } };
            }
            if (url.startsWith("/admin/cache/keys?")) {
                return fake.keys[url];
            }
            if (url.startsWith("/admin/products?") && url.includes("&name=")) {
                return { data: { products: [{ id: "p1", name: "Mug <big>", skus: ["M-1"] }, { id: "p2", name: "Cup" }] } };
            }
            if (url.startsWith("/admin/products?")) {
                return { data: { products: [{ id: "p2", name: "Cup" }, { id: "p3", name: "Mugs set" }, { id: 'q"<&', name: "Odd" }] } };
            }
            if (url.startsWith("/admin/pages?")) {
                return { data: { pages: [] } };
            }
            if (url.startsWith("/admin/content-blocks?")) {
                return { error: { code: "forbidden", message: "no" } };
            }
            return fake.answers[url];
        }
    };
    return fake;
}

function mountChooser(fake, extra) {
    installPickerDOM();
    const host = document.createElement("span");
    const otherField = document.createElement("label");
    const valueInput = document.createElement("input");
    const ui = chooser.mount(Object.assign({ host, otherField, valueInput, api: fake.api, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, otherField, valueInput, ui };
}

const choose = (host, code) => {
    const sel = host.querySelector("[data-cache-choice]");
    sel.value = code;
    sel.dispatchEvent({ type: "change" });
};

test("mount: tag mode lists the families and Other value; a fixed tag is the value", async () => {
    const fake = fakeAPI();
    const { host, otherField, valueInput, ui } = mountChooser(fake);
    valueInput.value = "left over";
    ui.setMode("tag");
    assert.equal(valueInput.value, "", "a new mode starts over");
    await ui.ready;
    assert.deepEqual(fake.calls, ["/admin/cache/catalog"]);
    assert.equal(otherField.hidden, true, "the free text waits for Other value");
    assert.match(host.innerHTML, /^<label>Tag <select data-cache-choice><option value="">Choose…<\/option><option value="product">Product<\/option><option value="category">Category<\/option>.*<option value="listing">Listings &lt;and&gt; search<\/option><option value="__other">Other value…<\/option><\/select><\/label>$/);
    choose(host, "listing");
    assert.equal(valueInput.value, "fpc:listing");
    assert.match(host.innerHTML, /<option value="listing" selected>/);
    assert.match(host.innerHTML, /<p class="admin-muted">Listings &amp; search\.<\/p><p data-cache-preview>Will clear tag <code>fpc:listing<\/code>\.<\/p><p class="admin-muted" data-cache-count>Counting entries…<\/p>$/);
    document.activeElement = null;
    choose(host, "listing");
    assert.equal(document.activeElement, null, "a fixed choice leaves focus alone");
    choose(host, "__other");
    assert.match(host.innerHTML, /<option value="__other" selected>Other value…<\/option>/);
    assert.equal(otherField.hidden, false);
    assert.equal(valueInput.value, "");
    assert.equal(document.activeElement, valueInput, "focus goes to the free text");
    assert.doesNotMatch(host.innerHTML, /data-cache-preview/);
    choose(host, "");
    assert.equal(otherField.hidden, true);
    assert.equal(valueInput.value, "");
    assert.doesNotMatch(host.innerHTML, /admin-muted|preview/);

    ui.setMode("prefix");
    assert.match(host.innerHTML, /^<label>Prefix <select data-cache-choice><option value="">Choose…<\/option><option value="pages">Full pages<\/option><option value="product">Product entries<\/option><option value="__other">Other value…<\/option>/);
    choose(host, "pages");
    assert.equal(valueInput.value, "fpc:v1:");
    assert.match(host.innerHTML, /Will clear prefix <code>fpc:v1:<\/code>/);
    ui.setMode("key");
    assert.match(host.innerHTML, /^<label>Find stored keys /);
    assert.equal(otherField.hidden, true, "a key is searched first");
    assert.equal(valueInput.value, "");
    ui.setMode("all");
    assert.equal(host.innerHTML, "");
});

test("mount: a product is searched by name and SKU, picked, and changed", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const delays = [];
    const { host, valueInput, ui } = mountChooser(fake, { setTimeout: (fn, ms) => { timers.push(fn); delays.push(ms); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    ui.setMode("tag");
    await ui.ready;
    choose(host, "product");
    assert.equal(valueInput.value, "");
    assert.match(host.innerHTML, /<label>Find products <input type="search" data-cache-search value="" autocomplete="off"><\/label><p class="admin-muted">Type at least 2 characters\.<\/p><p data-cache-preview><\/p>/);
    const input = host.querySelector("[data-cache-search]");
    input.value = "m";
    input.dispatchEvent({ type: "input" });
    input.value = "mu";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1], "typing again restarts the wait");
    assert.deepEqual(delays, [300, 300]);
    timers[1]();
    assert.ok(await waitFor(() => /data-cache-pick=/.test(host.innerHTML)));
    assert.deepEqual(fake.calls.slice(1), ["/admin/products?offset=0&limit=10&name=mu", "/admin/products?offset=0&limit=10&sku=mu"]);
    assert.match(host.innerHTML, /<ul class="cache-clear-results"><li><button type="button" class="secondary outline" data-cache-pick="0">Mug &lt;big&gt; \(M-1\)<\/button><\/li><li><button type="button" class="secondary outline" data-cache-pick="1">Cup<\/button><\/li><li><button type="button" class="secondary outline" data-cache-pick="2">Mugs set<\/button><\/li><li><button type="button" class="secondary outline" data-cache-pick="3">Odd<\/button><\/li><\/ul>/, "name and SKU matches, each once");
    assert.match(host.innerHTML, /data-cache-search value="mu"/);
    assert.equal(document.activeElement, host.querySelector("[data-cache-search]"), "focus stays in the search");
    host.querySelector('[data-cache-pick="0"]').dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "product:p1");
    assert.match(host.innerHTML, /<p>Selected: <strong>Mug &lt;big&gt; \(M-1\)<\/strong> <button type="button" class="secondary outline" data-cache-change>Change<\/button><\/p><p data-cache-preview>Will clear tag <code>product:p1<\/code>\.<\/p>/);
    host.querySelector("[data-cache-change]").dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "");
    assert.match(host.innerHTML, /data-cache-search value="mu"/, "the search is kept");
    assert.match(host.innerHTML, /data-cache-pick="2">Mugs set/);
    const lookups = () => fake.calls.filter((u) => !u.startsWith("/admin/cache/count?")).length;
    assert.equal(lookups(), 3, "Change asks nothing new for a search");

    const short = host.querySelector("[data-cache-search]");
    short.value = " a ";
    short.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.match(host.innerHTML, /Type at least 2 characters/);
    assert.equal(lookups(), 3, "one character asks nothing");

    ui.setMode("prefix");
    choose(host, "product");
    const again = host.querySelector("[data-cache-search]");
    again.value = "cup";
    again.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => /data-cache-pick="1">Cup/.test(host.innerHTML)));
    host.querySelector('[data-cache-pick="1"]').dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "product:p2:");
    assert.match(host.innerHTML, /Will clear prefix <code>product:p2:<\/code>/);
    ui.setMode("tag");
    choose(host, "product");
    const odd = host.querySelector("[data-cache-search]");
    odd.value = "odd";
    odd.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => /data-cache-pick=/.test(host.innerHTML)));
    host.querySelector('[data-cache-pick="3"]').dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, 'product:q"<&');
    assert.match(host.innerHTML, /Will clear tag <code>product:q&quot;&lt;&amp;<\/code>\./);
});

test("mount: categories, stores and languages are a select", async () => {
    const fake = fakeAPI();
    const { host, valueInput, ui } = mountChooser(fake);
    ui.setMode("tag");
    await ui.ready;
    choose(host, "category");
    assert.match(host.innerHTML, /<p>Loading categories…<\/p>/);
    assert.ok(await waitFor(() => /data-cache-pick-select/.test(host.innerHTML)));
    assert.match(host.innerHTML, /<label>Category <select data-cache-pick-select><option value="">Choose…<\/option><option value="c1">Kitchen<\/option><option value="c2">— Mugs<\/option><\/select><\/label>/);
    assert.doesNotMatch(host.innerHTML, /No categories yet/);
    const sel = host.querySelector("[data-cache-pick-select]");
    sel.value = "c2";
    sel.dispatchEvent({ type: "change" });
    assert.equal(valueInput.value, "category:c2");
    assert.match(host.innerHTML, /Selected: <strong>— Mugs<\/strong>/);
    host.querySelector("[data-cache-change]").dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "");
    assert.ok(await waitFor(() => /data-cache-pick-select/.test(host.innerHTML)));
    assert.equal(fake.calls.filter((u) => u === "/admin/categories").length, 2, "Change loads the list again");
    const none = host.querySelector("[data-cache-pick-select]");
    none.value = "zz";
    none.dispatchEvent({ type: "change" });
    assert.equal(valueInput.value, "", "an unknown choice picks nothing");

    choose(host, "branding");
    assert.ok(await waitFor(() => /<option value="s1">EU \(eu\)<\/option>/.test(host.innerHTML)));
    const store = host.querySelector("[data-cache-pick-select]");
    store.value = "s1";
    store.dispatchEvent({ type: "change" });
    assert.equal(valueInput.value, "branding:s1");

    choose(host, "lang");
    assert.ok(await waitFor(() => /<option value="en">en<\/option><option value="pl">pl<\/option>/.test(host.innerHTML)));
    const lang = host.querySelector("[data-cache-pick-select]");
    lang.value = "pl";
    lang.dispatchEvent({ type: "change" });
    assert.equal(valueInput.value, "lang:pl");

    fake.answers["/admin/categories"] = { data: { categories: [] } };
    choose(host, "category");
    assert.ok(await waitFor(() => /No categories yet\./.test(host.innerHTML)));
    fake.answers["/admin/categories"] = { data: { categories: [{ id: 'c"1', name: "<b>" }] } };
    choose(host, "listing");
    choose(host, "category");
    assert.ok(await waitFor(() => /<option value="c&quot;1">&lt;b&gt;<\/option>/.test(host.innerHTML)));

    // A list answer that comes after another choice is dropped.
    let release;
    fake.answers["/admin/categories"] = new Promise((r) => { release = () => r({ data: { categories: [{ id: "late", name: "Late" }] } }); });
    choose(host, "listing");
    choose(host, "category");
    choose(host, "branding");
    assert.ok(await waitFor(() => /<option value="s1">/.test(host.innerHTML)));
    release();
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(host.innerHTML, /Late/);
    assert.match(host.innerHTML, /<option value="s1">EU \(eu\)<\/option>/);
});

test("mount: lookups that fail or are refused point to Other value; a stale answer is dropped", async () => {
    const fake = fakeAPI();
    const { host, valueInput, ui } = mountChooser(fake);
    ui.setMode("tag");
    await ui.ready;
    choose(host, "cms");
    const input = host.querySelector("[data-cache-search]");
    input.value = "hero";
    input.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => /role="alert"/.test(host.innerHTML)));
    assert.match(host.innerHTML, /<p role="alert">Your account cannot look up content blocks\. Choose Other value… and type the id\.<\/p>/);
    assert.doesNotMatch(host.innerHTML, /No content blocks found|Type at least/);

    choose(host, "page");
    const page = host.querySelector("[data-cache-search]");
    page.value = "zz";
    page.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => /No content pages found\./.test(host.innerHTML)));

    fake.answers["/admin/stores"] = { error: { code: "internal" } };
    choose(host, "branding");
    assert.ok(await waitFor(() => /Could not load stores\. Choose Other value… and type the id\./.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /Loading stores/);
    fake.answers["/admin/stores"] = undefined;
    choose(host, "lang");
    assert.ok(await waitFor(() => /Could not load languages\./.test(host.innerHTML)));
    const throwing = fakeAPI();
    throwing.answers = null;
    const t2 = mountChooser(throwing);
    t2.ui.setMode("tag");
    await t2.ui.ready;
    choose(t2.host, "category");
    assert.ok(await waitFor(() => /Could not load categories\./.test(t2.host.innerHTML)), "a rejected lookup too");

    // A search answer that comes after another choice is dropped.
    const releases = [];
    const release = () => releases.forEach((fn) => fn());
    const slow = fakeAPI();
    const inner = slow.api;
    slow.api = (url) => url.startsWith("/admin/products?") ? new Promise((r) => { releases.push(() => r(inner(url))); }) : inner(url);
    const s = mountChooser(slow);
    s.ui.setMode("tag");
    await s.ui.ready;
    choose(s.host, "product");
    const q = s.host.querySelector("[data-cache-search]");
    q.value = "mug";
    q.dispatchEvent({ type: "input" });
    choose(s.host, "page");
    release();
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(s.host.innerHTML, /data-cache-pick/);
    assert.match(s.host.innerHTML, /Type at least 2 characters/);

    // A rejected search reads as a failure, not as no results.
    const rej = fakeAPI();
    rej.api = (url) => url.startsWith("/admin/products?") ? Promise.reject(new Error("down")) : fakeAPI().api(url);
    const r = mountChooser(rej);
    r.ui.setMode("tag");
    await r.ui.ready;
    choose(r.host, "product");
    const rq = r.host.querySelector("[data-cache-search]");
    rq.value = "mug";
    rq.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => /Could not load products\./.test(r.host.innerHTML)));
    assert.equal(valueInput.value, "");
});

test("mount: catalog codes and labels are escaped", async () => {
    const fake = fakeAPI();
    fake.catalog = { data: { tags: [{ code: 'a"b', label: "<L>", description: "<D>", value: "v" }], prefixes: [] } };
    const { host, valueInput, ui } = mountChooser(fake);
    ui.setMode("tag");
    await ui.ready;
    assert.match(host.innerHTML, /<option value="a&quot;b">&lt;L&gt;<\/option>/);
    choose(host, 'a"b');
    assert.equal(valueInput.value, "v");
    assert.match(host.innerHTML, /<p class="admin-muted">&lt;D&gt;<\/p>/);
});

test("mount: without the catalog the value is typed; reset starts over", async () => {
    for (const answer of [{ data: { tags: [] } }, { error: { code: "forbidden" } }, Promise.reject(new Error("x"))]) {
        const fake = fakeAPI();
        fake.catalog = answer;
        if (answer instanceof Promise) {
            answer.catch(() => {});
        }
        const { host, otherField, ui } = mountChooser(fake);
        ui.setMode("tag");
        await ui.ready;
        assert.equal(otherField.hidden, false);
        assert.equal(host.innerHTML, '<p class="admin-muted">The list of tags did not load; type the value.</p>');
        ui.setMode("key");
        assert.match(host.innerHTML, /^<label>Find stored keys /, "keys need no catalog");
    }
    const fake = fakeAPI();
    let resolve;
    fake.catalog = new Promise((r) => { resolve = r; });
    const { host, otherField, valueInput, ui } = mountChooser(fake);
    ui.setMode("tag");
    assert.equal(otherField.hidden, false, "typing works while the list loads");
    assert.equal(host.innerHTML, "");
    resolve({ data: CATALOG });
    await ui.ready;
    assert.equal(otherField.hidden, true);
    choose(host, "listing");
    valueInput.value = "";
    ui.reset();
    assert.match(host.innerHTML, /<option value="" selected>|<option value="">Choose…<\/option><option value="product">/);
    assert.doesNotMatch(host.innerHTML, /selected/);
    assert.equal(otherField.hidden, true);
});

test("readableKey, keyItems and countText", () => {
    assert.equal(chooser.readableKey("fpc:v1:\x1fGET\x1f/p/mug\x1f\x1fen"), "fpc:v1: · GET · /p/mug ·  · en");
    assert.equal(chooser.readableKey("plain"), "plain");
    assert.deepEqual(chooser.keyItems({ supported: true, keys: ["a\x1fb", "c"] }), [{ id: "a\x1fb", label: "a · b" }, { id: "c", label: "c" }]);
    assert.equal(chooser.keyItems({ keys: "x" }), null);
    assert.equal(chooser.keyItems(null), null);
    assert.equal(chooser.countText({ known: true, count: 0 }), "0 entries.");
    assert.equal(chooser.countText({ known: true, count: 1 }), "1 entry.");
    assert.equal(chooser.countText({ known: true, count: 2 }), "2 entries.");
    assert.equal(chooser.countText({ known: true, count: 7, approximate: true }), "About 7 entries.");
    assert.equal(chooser.countText({ known: true, count: 10000, at_least: true }), "10000 or more entries.");
    assert.equal(chooser.countText({ known: true, count: 1, at_least: true }), "1 or more entry.");
    assert.equal(chooser.countText({ known: false, count: 0 }), "Number of entries unknown.");
    assert.equal(chooser.countText({ known: true }), "Number of entries unknown.");
    assert.equal(chooser.countText({ known: true, count: "3" }), "Number of entries unknown.");
    assert.equal(chooser.countText(null), "Number of entries unknown.");
});

test("mount: Key mode searches stored keys, shows them readably and picks the raw key", async () => {
    const fake = fakeAPI();
    const timers = [];
    const page = "fpc:v1:\x1fGET\x1f/p/<mug>";
    fake.keys["/admin/cache/keys?prefix=fpc%3Av1%3A"] = { data: { supported: true, keys: [page, "fpc:v1:x"], more: true } };
    fake.keys["/admin/cache/keys?prefix=fpc%3Av1%3Ax"] = { data: { supported: true, keys: ["fpc:v1:x"], more: false } };
    fake.keys["/admin/cache/keys?prefix=%20%E2%82%AC%20"] = { data: { supported: true, keys: [], more: false } };
    const { host, otherField, valueInput, ui } = mountChooser(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; } });
    await ui.ready;
    ui.setMode("key");
    assert.equal(otherField.hidden, true);
    assert.equal(host.innerHTML, '<label>Find stored keys <input type="search" data-cache-search value="" autocomplete="off"></label><p class="admin-muted">Type at least 3 characters from the start of the key.</p><p><button type="button" class="secondary outline" data-cache-key-type>Type the key instead</button></p>');
    const input = host.querySelector("[data-cache-search]");
    input.value = "fp";
    input.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.equal(fake.calls.length, 1, "two characters ask nothing");
    assert.match(host.innerHTML, /data-cache-search value="fp"/);
    const two = host.querySelector("[data-cache-search]");
    two.value = "\u{1F600}\u{1F600}";
    two.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.equal(fake.calls.length, 1, "characters are counted, not UTF-16 units");
    const q = host.querySelector("[data-cache-search]");
    q.value = "fpc:v1:";
    q.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => /data-cache-pick=/.test(host.innerHTML)));
    assert.deepEqual(fake.calls.slice(1), ["/admin/cache/keys?prefix=fpc%3Av1%3A"]);
    assert.equal(host.innerHTML, '<label>Find stored keys <input type="search" data-cache-search value="fpc:v1:" autocomplete="off"></label>' +
        '<ul class="cache-clear-results"><li><button type="button" class="secondary outline" data-cache-pick="0">fpc:v1: · GET · /p/&lt;mug&gt;</button></li><li><button type="button" class="secondary outline" data-cache-pick="1">fpc:v1:x</button></li></ul>' +
        '<p class="admin-muted">Showing the first 2; type more of the key.</p><p><button type="button" class="secondary outline" data-cache-key-type>Type the key instead</button></p>');
    assert.equal(document.activeElement, host.querySelector("[data-cache-search]"), "focus stays in the search");
    host.querySelector('[data-cache-pick="0"]').dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, page, "the raw key is sent");
    assert.equal(host.innerHTML, '<p>Selected: <strong>fpc:v1: · GET · /p/&lt;mug&gt;</strong> <button type="button" class="secondary outline" data-cache-change>Change</button></p><p data-cache-preview>Will clear key <code>fpc:v1: · GET · /p/&lt;mug&gt;</code>.</p>');
    assert.equal(fake.calls.length, 2, "a key is not counted");
    host.querySelector("[data-cache-change]").dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "");
    assert.match(host.innerHTML, /data-cache-search value="fpc:v1:"/, "the search is kept");
    assert.match(host.innerHTML, /data-cache-pick="1">fpc:v1:x/);
    assert.equal(fake.calls.length, 2);
    const all = host.querySelector("[data-cache-search]");
    all.value = "fpc:v1:x";
    all.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => /data-cache-search value="fpc:v1:x"/.test(host.innerHTML)));
    assert.match(host.innerHTML, /<\/ul><p><button type="button" class="secondary outline" data-cache-key-type>/, "every match shown, no hint to type more");

    const none = host.querySelector("[data-cache-search]");
    none.value = " € ";
    none.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => /No stored keys start with that\./.test(host.innerHTML)));
    assert.equal(fake.calls[fake.calls.length - 1], "/admin/cache/keys?prefix=%20%E2%82%AC%20", "the text is sent as typed");
    assert.doesNotMatch(host.innerHTML, /Showing the first|Type at least/);
    const back = host.querySelector("[data-cache-search]");
    back.value = "ab";
    back.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.match(host.innerHTML, /Type at least 3/, "a short search clears the results");
    assert.doesNotMatch(host.innerHTML, /No stored keys/);

    // Type the key instead keeps what was searched; Search stored keys goes back.
    host.querySelector("[data-cache-key-type]").dispatchEvent({ type: "click" });
    assert.equal(otherField.hidden, false);
    assert.equal(valueInput.value, "ab");
    assert.equal(document.activeElement, valueInput);
    assert.equal(host.innerHTML, '<p><button type="button" class="secondary outline" data-cache-key-find>Search stored keys</button></p>');
    host.querySelector("[data-cache-key-find]").dispatchEvent({ type: "click" });
    assert.equal(otherField.hidden, true);
    assert.equal(valueInput.value, "");
    assert.match(host.innerHTML, /data-cache-search value=""/, "the search starts over");
    const third = host.querySelector("[data-cache-search]");
    third.value = "fpc:v1:x";
    third.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => /data-cache-pick="0">fpc:v1:x/.test(host.innerHTML)));
    host.querySelector("[data-cache-key-type]").dispatchEvent({ type: "click" });
    valueInput.value = "typed";
    host.querySelector("[data-cache-key-find]").dispatchEvent({ type: "click" });
    assert.doesNotMatch(host.innerHTML, /data-cache-pick|role="alert"/, "old results go too");
    const fourth = host.querySelector("[data-cache-search]");
    fourth.value = "ab";
    fourth.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    host.querySelector("[data-cache-key-type]").dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "ab");
    valueInput.value = "kept";
    ui.reset();
    assert.match(host.innerHTML, /^<label>Find stored keys .*value=""/, "reset goes back to the search");
    host.querySelector("[data-cache-key-type]").dispatchEvent({ type: "click" });
    assert.equal(valueInput.value, "kept", "a typed value is not overwritten");
});

const rejected = () => {
    const p = Promise.reject(new Error("down"));
    p.catch(() => {});
    return p;
};

test("mount: Key mode without a key list, refused or failing, a stale answer dropped", async () => {
    const timers = [];
    const later = { setTimeout: (fn) => { timers.push(fn); return timers.length; } };
    const search = (host, text) => {
        const q = host.querySelector("[data-cache-search]");
        q.value = text;
        q.dispatchEvent({ type: "input" });
        timers[timers.length - 1]();
    };
    const fake = fakeAPI();
    fake.keys["/admin/cache/keys?prefix=sho"] = { data: { supported: false, keys: [], more: false } };
    const a = mountChooser(fake, later);
    a.ui.setMode("key");
    search(a.host, "sho");
    assert.ok(await waitFor(() => /cannot list/.test(a.host.innerHTML)));
    assert.equal(a.host.innerHTML, '<p class="admin-muted">This cache cannot list its keys; type the key.</p>');
    assert.equal(a.otherField.hidden, false);
    assert.equal(a.valueInput.value, "sho", "what was searched is kept");
    a.ui.reset();
    a.ui.setMode("key");
    assert.equal(a.otherField.hidden, false, "the shop's cache is not asked again");
    assert.match(a.host.innerHTML, /cannot list/);

    for (const [answer, text] of [
        [{ error: { code: "forbidden" } }, "Your account cannot search stored keys. Choose Type the key instead."],
        [{ error: { code: "validation" } }, "Could not search stored keys. Choose Type the key instead."],
        [{ data: { supported: true } }, "Could not search stored keys. Choose Type the key instead."],
        [{ data: {} }, "Could not search stored keys. Choose Type the key instead."],
        [rejected(), "Could not search stored keys. Choose Type the key instead."]
    ]) {
        const f = fakeAPI();
        f.keys["/admin/cache/keys?prefix=abc"] = answer;
        const b = mountChooser(f, later);
        b.ui.setMode("key");
        search(b.host, "abc");
        assert.ok(await waitFor(() => /role="alert"/.test(b.host.innerHTML)));
        assert.match(b.host.innerHTML, new RegExp('<p role="alert">' + text.replace(/\./g, "\\.") + '</p><p><button type="button" class="secondary outline" data-cache-key-type>'));
        assert.doesNotMatch(b.host.innerHTML, /Type at least|No stored keys/);
        assert.equal(b.otherField.hidden, true);
        b.host.querySelector("[data-cache-key-type]").dispatchEvent({ type: "click" });
        b.host.querySelector("[data-cache-key-find]").dispatchEvent({ type: "click" });
        assert.doesNotMatch(b.host.innerHTML, /role="alert"/, "searching again starts without the message");
        search(b.host, "abc");
        assert.ok(await waitFor(() => /role="alert"/.test(b.host.innerHTML)));
        search(b.host, "ab");
        assert.doesNotMatch(b.host.innerHTML, /role="alert"/, "a short search clears the message");
        assert.match(b.host.innerHTML, /Type at least 3/);
    }

    // A search answer that comes after a newer search, or after Type the
    // key instead, is dropped.
    const slowKeys = () => {
        const f = fakeAPI();
        const releases = [];
        f.keys["/admin/cache/keys?prefix=abc"] = new Promise((r) => { releases.push(() => r({ data: { supported: true, keys: ["abc-late"] } })); });
        f.keys["/admin/cache/keys?prefix=abd"] = { data: { supported: true, keys: ["abd-now"] } };
        return { f, release: () => releases.forEach((fn) => fn()) };
    };
    const c1 = slowKeys();
    const c = mountChooser(c1.f, later);
    c.ui.setMode("key");
    search(c.host, "abc");
    search(c.host, "abd");
    assert.ok(await waitFor(() => /abd-now/.test(c.host.innerHTML)));
    c1.release();
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(c.host.innerHTML, /abc-late/);
    assert.match(c.host.innerHTML, /abd-now/);
    const d1 = slowKeys();
    const d = mountChooser(d1.f, later);
    d.ui.setMode("key");
    search(d.host, "abc");
    d.host.querySelector("[data-cache-key-type]").dispatchEvent({ type: "click" });
    d.host.querySelector("[data-cache-key-find]").dispatchEvent({ type: "click" });
    d1.release();
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(d.host.innerHTML, /abc-late/);
    assert.match(d.host.innerHTML, /Type at least 3/);
});

test("mount: a tag or prefix chosen from the list shows its count", async () => {
    const fake = fakeAPI();
    fake.counts["/admin/cache/count?tag=fpc%3Alisting"] = { data: { known: true, count: 12 } };
    fake.counts["/admin/cache/count?prefix=fpc%3Av1%3A"] = { data: { known: true, count: 10000, at_least: true } };
    fake.counts["/admin/cache/count?tag=category%3Ac1"] = { error: { code: "internal" } };
    const { host, valueInput, ui } = mountChooser(fake);
    ui.setMode("tag");
    await ui.ready;
    choose(host, "listing");
    assert.match(host.innerHTML, /<p data-cache-preview>Will clear tag <code>fpc:listing<\/code>\.<\/p><p class="admin-muted" data-cache-count>Counting entries…<\/p>$/);
    assert.ok(await waitFor(() => /12 entries\./.test(host.innerHTML)));
    assert.equal(fake.calls[fake.calls.length - 1], "/admin/cache/count?tag=fpc%3Alisting");
    assert.match(host.innerHTML, /<p class="admin-muted" data-cache-count>12 entries\.<\/p>$/);
    choose(host, "product");
    assert.doesNotMatch(host.innerHTML, /data-cache-count/, "no value, no count");
    choose(host, "__other");
    assert.doesNotMatch(host.innerHTML, /data-cache-count/);

    choose(host, "category");
    assert.ok(await waitFor(() => /data-cache-pick-select/.test(host.innerHTML)));
    const sel = host.querySelector("[data-cache-pick-select]");
    sel.value = "c1";
    sel.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => /Number of entries unknown\./.test(host.innerHTML)), "a failed count reads as unknown");
    fake.counts["/admin/cache/count?tag=category%3Ac1"] = rejected();
    host.querySelector("[data-cache-change]").dispatchEvent({ type: "click" });
    assert.doesNotMatch(host.innerHTML, /data-cache-count/, "Change drops the count");
    assert.ok(await waitFor(() => /data-cache-pick-select/.test(host.innerHTML)));
    const again = host.querySelector("[data-cache-pick-select]");
    again.value = "c1";
    again.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => /Number of entries unknown\./.test(host.innerHTML)), "a rejected count too");

    ui.setMode("prefix");
    choose(host, "pages");
    assert.ok(await waitFor(() => /10000 or more entries\./.test(host.innerHTML)));
    assert.equal(fake.calls[fake.calls.length - 1], "/admin/cache/count?prefix=fpc%3Av1%3A");

    // A count that comes after another choice is dropped.
    let release;
    fake.counts["/admin/cache/count?prefix=fpc%3Av1%3A"] = new Promise((r) => { release = () => r({ data: { known: true, count: 99 } }); });
    choose(host, "product");
    choose(host, "pages");
    choose(host, "product");
    release();
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(host.innerHTML, /99|data-cache-count/);
    ui.setMode("key");
    assert.equal(valueInput.value, "");
    ui.setMode("all");
    assert.equal(host.innerHTML, "");
});

test("admin.js mounts the chooser in the clear form and resets it after a clear", () => {
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const page = src.slice(src.indexOf("function renderCacheAdminPage("));
    assert.match(page, /<span id="cache-clear-choice"><\/span><label id="cache-clear-other">Value <input type="text" name="value" id="cache-clear-value" autocomplete="off"><\/label>/);
    assert.match(page, /var chooser = window\.ShopandaCacheClearChooser \? window\.ShopandaCacheClearChooser\.mount\(\{\s+host: document\.getElementById\("cache-clear-choice"\),\s+otherField: document\.getElementById\("cache-clear-other"\),\s+valueInput: document\.getElementById\("cache-clear-value"\),\s+api: api\s+\}\) : null;/);
    assert.match(page, /chooser\.setMode\(modeSelect\.value\);\s+modeSelect\.addEventListener\("change", function \(\) \{\s+chooser\.setMode\(modeSelect\.value\);/);
    assert.match(page, /onCleared: function \(\) \{\s+if \(chooser\) \{\s+chooser\.reset\(\);/);
});
