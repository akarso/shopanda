"use strict";

// PR-1978: listing filters in place. A tiny fake DOM covers the selectors
// listing-filters.js uses; the browser check covers real DOMParser and fetch.
const test = require("node:test");
const assert = require("node:assert/strict");
const listing = require("../../../../themes/default/static/js/listing-filters.js");

// --- fake DOM ---------------------------------------------------------------

function parseCompound(sel) {
    const out = { tag: null, id: null, classes: [], attrs: [], notAttrs: [] };
    const re = /([a-z]+)|#([\w-]+)|\.([\w-]+)|:not\(\[([\w-]+)\]\)|\[([\w-]+)\]/gy;
    let m;
    while ((m = re.exec(sel)) !== null) {
        if (m[1]) out.tag = m[1].toUpperCase();
        else if (m[2]) out.id = m[2];
        else if (m[3]) out.classes.push(m[3]);
        else if (m[4]) out.notAttrs.push(m[4]);
        else if (m[5]) out.attrs.push(m[5]);
    }
    return out;
}

function matches(el, selector) {
    if (!el.tagName || el.tagName === "#TEXT") return false;
    return selector.split(",").some((part) => {
        const c = parseCompound(part.trim());
        if (c.tag && el.tagName !== c.tag) return false;
        if (c.id && el.attrs.id !== c.id) return false;
        if (c.classes.some((name) => !el.classList.contains(name))) return false;
        if (c.attrs.some((name) => !el.hasAttribute(name))) return false;
        if (c.notAttrs.some((name) => el.hasAttribute(name))) return false;
        return true;
    });
}

const fragments = new Map();
let fragmentSeq = 0;

function text(value) {
    return { tagName: "#TEXT", nodeType: 3, nodeValue: value, childNodes: [], get textContent() { return value; } };
}

function el(tag, attrs, children) {
    const node = {
        tagName: tag.toUpperCase(),
        nodeType: 1,
        attrs: Object.assign({}, attrs || {}),
        childNodes: [],
        parentNode: null,
        listeners: {},
        focused: false,
        get className() { return this.attrs.class || ""; },
        set className(v) { this.attrs.class = v; },
        get classList() {
            const names = (this.attrs.class || "").split(/\s+/).filter(Boolean);
            return { contains: (n) => names.includes(n) };
        },
        get open() { return this.hasAttribute("open"); },
        get textContent() { return this.childNodes.map((c) => c.textContent).join(""); },
        set textContent(v) { this.childNodes = [text(v)]; },
        get innerHTML() {
            const key = "frag-" + (++fragmentSeq);
            fragments.set(key, this.childNodes);
            return key;
        },
        set innerHTML(key) {
            this.childNodes = [];
            (fragments.get(key) || []).forEach((child) => this.appendChild(child));
        },
        getAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n) ? this.attrs[n] : null; },
        setAttribute(n, v) { this.attrs[n] = String(v); },
        removeAttribute(n) { delete this.attrs[n]; },
        hasAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n); },
        appendChild(child) { child.parentNode = this; this.childNodes.push(child); return child; },
        removeChild(child) { this.childNodes = this.childNodes.filter((c) => c !== child); child.parentNode = null; },
        contains(other) {
            for (let n = other; n; n = n.parentNode) if (n === this) return true;
            return false;
        },
        matches(sel) { return matches(this, sel); },
        closest(sel) {
            for (let n = this; n && n.nodeType === 1; n = n.parentNode) if (matches(n, sel)) return n;
            return null;
        },
        querySelectorAll(sel) {
            const found = [];
            const walk = (n) => n.childNodes.forEach((c) => { if (matches(c, sel)) found.push(c); walk(c); });
            walk(this);
            return found;
        },
        querySelector(sel) { return this.querySelectorAll(sel)[0] || null; },
        addEventListener(type, fn) { (this.listeners[type] = this.listeners[type] || []).push(fn); },
        dispatch(type, event) { (this.listeners[type] || []).forEach((fn) => fn(event)); },
        focus() { this.focused = true; },
        scrollIntoView() {},
    };
    (children || []).forEach((c) => node.appendChild(typeof c === "string" ? text(c) : c));
    return node;
}

// listingMain builds a listing <main> like product_list.html.
function listingMain(opts) {
    const group = (name, open, chips) => el("details", Object.assign({ class: "facet-group" }, open ? { open: "" } : {}), [
        el("summary", {}, [name]),
        el("div", { class: "facet-list" }, chips.map((c) =>
            el("a", Object.assign({ class: "chip", href: c.href }, c.selected ? { "aria-current": "true" } : {}), [c.label + " ", el("strong", {}, [String(c.count || 1)])]))),
    ]);
    return el("main", { id: "content" }, [
        el("p", { "data-listing-summary": "" }, [opts.summary]),
        el("div", { class: "listing-layout" }, [
            el("details", Object.assign({ class: "listing-filters-disclosure" }, opts.panelOpen === false ? {} : { open: "" }), [
                el("summary", { class: "listing-filters-disclosure__summary" }, ["Filters"]),
                el("aside", { class: "listing-filters" }, [
                    group("Color", true, [{ label: "Red", href: "/products?attr_color=red", selected: opts.redSelected }]),
                    group("Material", opts.materialOpen === true, [{ label: "Metal", href: "/products?attr_material=metal" }]),
                ]),
            ]),
            el("div", { class: "listing-results" }, [
                el("nav", { class: "pagination" }, [el("a", { class: "chip", href: "/products?page=2" }, ["2"])]),
            ]),
            el("script", { src: "/static/js/range-filter.js" }),
        ]),
    ]);
}

function harness(opts) {
    opts = opts || {};
    const main = listingMain({ summary: "Showing 9 product(s)", panelOpen: opts.panelOpen, materialOpen: opts.materialOpen });
    const body = el("body", {}, [main]);
    const doc = el("document", {}, [body]);
    doc.body = body;
    doc.title = "All Products";
    doc.createElement = (tag) => el(tag, {});
    const store = Object.assign({}, opts.store || {});
    const calls = { fetch: [], push: [], replace: [], assign: [] };
    const pages = opts.pages || {};
    const win = {
        location: {
            href: "http://shop.test/products",
            origin: "http://shop.test",
            assign(url) { calls.assign.push(url); },
        },
        history: {
            state: null,
            pushState(state, _t, url) { calls.push.push(url); this.state = state; },
            replaceState(state, _t, url) { calls.replace.push(url); this.state = state; },
        },
        sessionStorage: {
            getItem(k) { return Object.prototype.hasOwnProperty.call(store, k) ? store[k] : null; },
            setItem(k, v) { store[k] = v; },
        },
        fetch(url) {
            calls.fetch.push(url);
            if (opts.fetchFails) return Promise.reject(new Error("offline"));
            const page = pages[url];
            return Promise.resolve({
                ok: !!page,
                redirected: false,
                headers: { get: () => "text/html; charset=utf-8" },
                text: () => Promise.resolve(url),
            });
        },
        DOMParser: function () {
            this.parseFromString = (key) => {
                const parsedMain = pages[key]();
                const parsed = el("document", {}, [el("body", {}, [parsedMain])]);
                parsed.title = "Filtered";
                return parsed;
            };
        },
        FormData: function (form) {
            this.forEach = (fn) => form.querySelectorAll("input").forEach((i) => { if (i.attrs.name) fn(i.attrs.value || "", i.attrs.name); });
        },
        addEventListener(type, fn) { doc.addEventListener("win:" + type, fn); },
    };
    const api = listing.bind(doc, win);
    return { doc, win, main, calls, store, api };
}

const flush = () => new Promise((resolve) => setImmediate(resolve));

function click(doc, target, extra) {
    let prevented = false;
    doc.dispatch("click", Object.assign({ target, button: 0, preventDefault() { prevented = true; this.defaultPrevented = true; } }, extra || {}));
    return () => prevented;
}

// --- tests ------------------------------------------------------------------

test("buildFormURL matches a GET form submission", () => {
    const url = listing.buildFormURL("/categories/shoes?old=1", "http://shop.test/categories/shoes?attr_color=red#top",
        [["attr_color", "red"], ["price_min", "10"], ["price_max", ""]]);
    assert.equal(url, "http://shop.test/categories/shoes?attr_color=red&price_min=10&price_max=");
});

test("labelText drops the count badge", () => {
    const chip = el("a", { class: "chip" }, ["Red ", el("strong", {}, ["3"])]);
    assert.equal(listing.labelText(chip), "Red");
    assert.equal(listing.labelText(el("a", {}, [el("span", {}, ["Next"])])), "Next");
});

test("applyIntents opens and closes groups but keeps a selected group open", () => {
    const main = listingMain({ summary: "x", redSelected: true, panelOpen: false });
    const intents = listing.addIntent(listing.addIntent({ panel: null, open: [], closed: [] }, "Material", true), "Color", false);
    listing.applyIntents(main, intents, true, false);
    const groups = main.querySelectorAll("details.facet-group");
    assert.equal(groups[0].open, true, "Color has a selected chip");
    assert.equal(groups[1].open, true, "Material was opened by the shopper");
    assert.equal(main.querySelector(".listing-filters-disclosure").open, true);

    listing.applyIntents(main, null, false, false);
    assert.equal(main.querySelector(".listing-filters-disclosure").open, true, "full load never closes the panel");
    listing.applyIntents(main, null, false, true);
    assert.equal(main.querySelector(".listing-filters-disclosure").open, false, "swap mirrors a closed panel");
});

test("intents survive storage round trip; blocked storage is ignored", () => {
    const store = {};
    const win = { sessionStorage: { getItem: (k) => store[k] || null, setItem: (k, v) => { store[k] = v; } } };
    listing.writeIntents(win, { panel: true, open: ["Color"], closed: [] });
    assert.deepEqual(listing.readIntents(win), { panel: true, open: ["Color"], closed: [] });
    const blocked = { sessionStorage: { getItem() { throw new Error("denied"); }, setItem() { throw new Error("denied"); } } };
    listing.writeIntents(blocked, { panel: true, open: [], closed: [] });
    assert.deepEqual(listing.readIntents(blocked), { panel: null, open: [], closed: [] });
});

test("full load restores the panel and groups the shopper opened", () => {
    const page = harness({
        panelOpen: false,
        store: { "shopanda-listing-filters": JSON.stringify({ panel: true, open: ["Material"], closed: [] }) },
    });
    assert.equal(page.main.querySelector(".listing-filters-disclosure").open, true);
    assert.equal(page.main.querySelectorAll("details.facet-group")[1].open, true);
    assert.deepEqual(page.calls.replace, ["http://shop.test/products"]);
});

test("chip click swaps the listing in place and pushes the link URL", async () => {
    const target = "http://shop.test/products?attr_material=metal";
    const page = harness({
        materialOpen: true,
        pages: { [target]: () => listingMain({ summary: "Showing 2 product(s)", redSelected: false }) },
    });
    const metal = page.main.querySelectorAll("a.chip")[1];
    const prevented = click(page.doc, metal);
    assert.equal(prevented(), true);
    await flush();
    assert.deepEqual(page.calls.fetch, [target]);
    assert.deepEqual(page.calls.push, [target]);
    assert.deepEqual(page.calls.assign, []);
    assert.equal(page.doc.title, "Filtered");
    assert.equal(page.main.querySelector("[data-listing-summary]").textContent, "Showing 2 product(s)");
    assert.equal(page.main.querySelectorAll("details.facet-group")[1].open, true, "Material stays open");
    assert.equal(page.main.querySelector("script"), null, "scripts from the response are dropped");
    assert.equal(page.doc.querySelector("[data-listing-live]").textContent, "Showing 2 product(s)");
    assert.equal(page.main.querySelectorAll("a.chip")[1].focused, true, "focus returns to the same chip");
    assert.equal(page.main.hasAttribute("aria-busy"), false);
    assert.deepEqual(JSON.parse(page.store["shopanda-listing-filters"]).open, ["Material"]);
});

test("pagination focuses the results", async () => {
    const target = "http://shop.test/products?page=2";
    const page = harness({ pages: { [target]: () => listingMain({ summary: "Page 2" }) } });
    click(page.doc, page.main.querySelector(".pagination").querySelector("a"));
    await flush();
    assert.deepEqual(page.calls.push, [target]);
    assert.equal(page.main.querySelector(".listing-results").focused, true);
});

test("failed fetch falls back to a normal page load", async () => {
    const page = harness({ fetchFails: true });
    click(page.doc, page.main.querySelectorAll("a.chip")[0]);
    await flush();
    assert.deepEqual(page.calls.assign, ["http://shop.test/products?attr_color=red"]);
    assert.deepEqual(page.calls.push, []);
});

test("a response that is not a listing falls back to a normal page load", async () => {
    const page = harness({ pages: {} });
    click(page.doc, page.main.querySelectorAll("a.chip")[0]);
    await flush();
    assert.deepEqual(page.calls.assign, ["http://shop.test/products?attr_color=red"]);
});

test("modified clicks and links outside the listing are left alone", () => {
    const page = harness();
    const chip = page.main.querySelectorAll("a.chip")[0];
    assert.equal(click(page.doc, chip, { ctrlKey: true })(), false);
    assert.equal(click(page.doc, chip, { button: 1 })(), false);
    const outside = el("a", { href: "/cart" }, ["Cart"]);
    page.main.appendChild(outside);
    assert.equal(click(page.doc, outside)(), false);
    assert.deepEqual(page.calls.fetch, []);
});

test("back and forward reload the listing without a new history entry", async () => {
    const target = "http://shop.test/products";
    const page = harness({ pages: { [target]: () => listingMain({ summary: "Back" }) } });
    page.doc.dispatch("win:popstate", { state: { shopandaListing: true } });
    await flush();
    assert.deepEqual(page.calls.fetch, [target]);
    assert.deepEqual(page.calls.push, []);
    assert.equal(page.main.querySelector("[data-listing-summary]").textContent, "Back");
    page.doc.dispatch("win:popstate", { state: null });
    assert.equal(page.calls.fetch.length, 1);
});

test("price form submit loads the form URL in place", async () => {
    const target = "http://shop.test/products?attr_color=red&price_min=10&price_max=50";
    const page = harness({ pages: { [target]: () => listingMain({ summary: "Priced" }) } });
    const form = el("form", { "data-range-filter": "", method: "get", action: "/products" }, [
        el("input", { type: "hidden", name: "attr_color", value: "red" }),
        el("input", { type: "number", name: "price_min", value: "10" }),
        el("input", { type: "number", name: "price_max", value: "50" }),
    ]);
    page.main.querySelector(".listing-filters").appendChild(form);
    let prevented = false;
    page.doc.dispatch("submit", { target: form, preventDefault() { prevented = true; } });
    assert.equal(prevented, true);
    await flush();
    assert.deepEqual(page.calls.push, [target]);
});

test("summary clicks record the shopper's panel and group choices", () => {
    const page = harness({ materialOpen: false });
    const material = page.main.querySelectorAll("details.facet-group")[1];
    click(page.doc, material.querySelector("summary"));
    click(page.doc, page.main.querySelector(".listing-filters-disclosure__summary"));
    const saved = JSON.parse(page.store["shopanda-listing-filters"]);
    assert.deepEqual(saved.open, ["Material"]);
    assert.equal(saved.panel, false, "panel was open, the click closes it");
});
