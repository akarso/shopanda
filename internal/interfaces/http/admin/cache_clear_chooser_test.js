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
        answers: {
            "/admin/categories": { data: { categories: [{ id: "c1", name: "Kitchen", children: [{ id: "c2", name: "Mugs" }] }] } },
            "/admin/stores": { data: { stores: [{ ID: "s1", Name: "EU", Code: "eu", Language: "pl", ExtraLanguages: ["en"] }] } }
        },
        api: async (url) => {
            calls.push(url);
            if (url === "/admin/cache/catalog") {
                return fake.catalog;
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
    assert.match(host.innerHTML, /<p class="admin-muted">Listings &amp; search\.<\/p><p data-cache-preview>Will clear tag <code>fpc:listing<\/code>\.<\/p>$/);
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
    assert.equal(host.innerHTML, "");
    assert.equal(otherField.hidden, false, "a key is typed");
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
    assert.equal(fake.calls.length, 3, "Change asks nothing new for a search");

    const short = host.querySelector("[data-cache-search]");
    short.value = " a ";
    short.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.match(host.innerHTML, /Type at least 2 characters/);
    assert.equal(fake.calls.length, 3, "one character asks nothing");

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
        assert.equal(host.innerHTML, "", "keys need no list");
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

test("admin.js mounts the chooser in the clear form and resets it after a clear", () => {
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const page = src.slice(src.indexOf("function renderCacheAdminPage("));
    assert.match(page, /<span id="cache-clear-choice"><\/span><label id="cache-clear-other">Value <input type="text" name="value" id="cache-clear-value" autocomplete="off"><\/label>/);
    assert.match(page, /var chooser = window\.ShopandaCacheClearChooser \? window\.ShopandaCacheClearChooser\.mount\(\{\s+host: document\.getElementById\("cache-clear-choice"\),\s+otherField: document\.getElementById\("cache-clear-other"\),\s+valueInput: document\.getElementById\("cache-clear-value"\),\s+api: api\s+\}\) : null;/);
    assert.match(page, /chooser\.setMode\(modeSelect\.value\);\s+modeSelect\.addEventListener\("change", function \(\) \{\s+chooser\.setMode\(modeSelect\.value\);/);
    assert.match(page, /onCleared: function \(\) \{\s+if \(chooser\) \{\s+chooser\.reset\(\);/);
});
