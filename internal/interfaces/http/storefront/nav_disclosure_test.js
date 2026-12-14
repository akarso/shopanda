"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const shell = require("../../../../themes/default/static/js/nav-disclosure.js");

function classList(names) {
    const list = new Set(names);
    return {
        contains(name) {
            return list.has(name);
        },
    };
}

function element(tag, opts) {
    const node = {
        tagName: tag.toUpperCase(),
        classList: classList(opts.classes || []),
        open: !!opts.open,
        attrs: Object.assign({}, opts.attrs),
        children: opts.children || [],
        parent: null,
        listeners: {},
        getAttribute(name) {
            return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null;
        },
        setAttribute(name, value) {
            this.attrs[name] = value;
            if (name === "open") {
                this.open = true;
            }
        },
        removeAttribute(name) {
            delete this.attrs[name];
            if (name === "open") {
                this.open = false;
            }
        },
        contains(other) {
            if (other === this) {
                return true;
            }
            return this.children.some((child) => child.contains(other));
        },
        closest(selector) {
            if (selector === "details" && this.tagName === "DETAILS") {
                return this;
            }
            return this.parent ? this.parent.closest(selector) : null;
        },
        querySelectorAll(selector) {
            const found = [];
            walk(this, (el) => {
                if (matches(el, selector)) {
                    found.push(el);
                }
            });
            return found;
        },
        querySelector(selector) {
            return this.querySelectorAll(selector)[0] || null;
        },
        addEventListener(type, fn) {
            this.listeners[type] = this.listeners[type] || [];
            this.listeners[type].push(fn);
        },
        dispatch(type, event) {
            (this.listeners[type] || []).forEach((fn) => fn(event));
        },
    };
    node.children.forEach((child) => {
        child.parent = node;
    });
    return node;
}

function walk(node, visit) {
    visit(node);
    node.children.forEach((child) => walk(child, visit));
}

function matches(el, selector) {
    if (selector === ".mini-cart-shell") {
        return el.classList.contains("mini-cart-shell");
    }
    if (selector === ".site-nav-disclosure") {
        return el.classList.contains("site-nav-disclosure");
    }
    if (selector === "details.account-widget[open], details.cart-widget__details[open], details.site-category-menu[open], details.listing-sort[open]") {
        return el.tagName === "DETAILS" && el.open &&
            (el.classList.contains("account-widget") || el.classList.contains("cart-widget__details") ||
                el.classList.contains("site-category-menu") || el.classList.contains("listing-sort"));
    }
    return false;
}

function harness() {
    const shellEl = element("div", {
        classes: ["mini-cart-shell"],
        attrs: { "hx-get": "/fragments/mini-cart" },
    });
    const cart = element("details", {
        classes: ["cart-widget__details"],
        children: [shellEl],
    });
    const account = element("details", { classes: ["account-widget"] });
    const nav = element("details", { classes: ["site-nav-disclosure"] });
    const body = element("body", { children: [nav, account, cart] });
    const doc = element("document", { children: [body] });
    doc.body = body;
    const calls = [];
    const win = {
        matchMedia() {
            return { matches: false, addEventListener() {}, addListener() {} };
        },
        htmx: {
            ajax(method, url, opts) {
                calls.push({ method, url, target: opts.target });
            },
        },
    };
    shell.bind(doc, win);
    return { doc, body, cart, account, shellEl, calls };
}

test("opening the preview does not add a second fetch beside intersect", () => {
    const page = harness();
    page.cart.open = true;
    page.doc.dispatch("toggle", { target: page.cart });
    assert.equal(page.calls.length, 0);
});

test("cart-updated refreshes only while the preview is open", () => {
    const page = harness();
    page.body.dispatch("cart-updated", {});
    assert.equal(page.calls.length, 0);

    page.cart.open = true;
    page.body.dispatch("cart-updated", {});
    assert.equal(page.calls.length, 1);
    assert.equal(page.calls[0].url, "/fragments/mini-cart");
});

test("Escape inside a utility panel is consumed; Escape elsewhere is not", () => {
    const page = harness();
    page.cart.open = true;
    let prevented = false;
    page.doc.dispatch("keydown", {
        key: "Escape",
        target: page.shellEl,
        preventDefault() {
            prevented = true;
        },
    });
    assert.equal(page.cart.open, false);
    assert.equal(prevented, true);

    page.cart.open = true;
    prevented = false;
    const search = element("input", {});
    page.doc.dispatch("keydown", {
        key: "Escape",
        target: search,
        preventDefault() {
            prevented = true;
        },
    });
    assert.equal(page.cart.open, false);
    assert.equal(prevented, false);
});

test("color scheme cycles system, light, dark", () => {
    assert.equal(shell.nextScheme("system"), "light");
    assert.equal(shell.nextScheme("light"), "dark");
    assert.equal(shell.nextScheme("dark"), "system");
});

function schemePage(stored, blocked) {
    const attrs = {};
    const root = {
        setAttribute(name, value) { attrs[name] = value; },
        removeAttribute(name) { delete attrs[name]; },
    };
    const button = {
        attrs: { hidden: "" },
        listeners: {},
        setAttribute(name, value) { this.attrs[name] = value; },
        removeAttribute(name) { delete this.attrs[name]; },
        addEventListener(type, fn) { this.listeners[type] = fn; },
    };
    const store = stored ? { "shopanda-theme": stored } : {};
    const doc = {
        documentElement: root,
        querySelector(sel) { return sel === "[data-scheme-toggle]" ? button : null; },
    };
    const win = {
        localStorage: blocked ? null : {
            getItem(k) { return Object.prototype.hasOwnProperty.call(store, k) ? store[k] : null; },
            setItem(k, v) { store[k] = v; },
            removeItem(k) { delete store[k]; },
        },
    };
    shell.bindScheme(doc, win);
    return { attrs, button, store };
}

test("scheme toggle shows itself and paints the stored choice", () => {
    const page = schemePage("dark");
    assert.equal(page.attrs["data-theme"], "dark");
    assert.equal(Object.prototype.hasOwnProperty.call(page.button.attrs, "hidden"), false);
    assert.match(page.button.attrs["aria-label"], /Color scheme: dark\. Switch to system\./);
});

test("scheme toggle stores light and dark and clears system", () => {
    const page = schemePage(null);
    assert.equal(page.attrs["data-theme"], undefined);
    page.button.listeners.click();
    assert.equal(page.store["shopanda-theme"], "light");
    assert.equal(page.attrs["data-theme"], "light");
    page.button.listeners.click();
    assert.equal(page.store["shopanda-theme"], "dark");
    page.button.listeners.click();
    assert.equal(page.store["shopanda-theme"], undefined);
    assert.equal(page.attrs["data-theme"], undefined);
});

test("scheme toggle works without storage", () => {
    const page = schemePage(null, true);
    page.button.listeners.click();
    assert.equal(page.attrs["data-theme"], "light");
});

// ── PR-2122: header submenus on touch tablets ──────────────────────────

function node(tag, children, attrs) {
    const classes = new Set();
    const el = {
        tagName: tag.toUpperCase(),
        children: children || [],
        parentNode: null,
        attrs: Object.assign({}, attrs),
        listeners: {},
        classList: {
            add(c) { classes.add(c); },
            remove(c) { classes.delete(c); },
            contains(c) { return classes.has(c); },
        },
        getAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n) ? this.attrs[n] : null; },
        setAttribute(n, v) { this.attrs[n] = String(v); },
        removeAttribute(n) { delete this.attrs[n]; },
        contains(other) {
            for (let cur = other; cur; cur = cur.parentNode) {
                if (cur === this) {
                    return true;
                }
            }
            return false;
        },
        closest(sel) {
            for (let cur = this; cur; cur = cur.parentNode) {
                if (sel === "a" && cur.tagName === "A") {
                    return cur;
                }
            }
            return null;
        },
        addEventListener(type, fn) { (this.listeners[type] = this.listeners[type] || []).push(fn); },
        fire(type, ev) { (this.listeners[type] || []).forEach((fn) => fn(ev)); },
    };
    el.children.forEach((c) => { c.parentNode = el; });
    return el;
}

function touchNav(wideMatches) {
    const deepLink = node("a", [], { href: "/c/boots/ankle" });
    const deepItem = node("li", [deepLink, node("ul", [node("li", [node("a", [], { href: "/c/x" })])])]);
    const shopLink = node("a", [], { href: "/shop" });
    const shop = node("li", [shopLink, node("ul", [deepItem])]);
    const saleLink = node("a", [], { href: "/sale" });
    const sale = node("li", [saleLink, node("ul", [node("li", [node("a", [], { href: "/sale/a" })])])]);
    const plainLink = node("a", [], { href: "/about" });
    const plain = node("li", [plainLink]);
    const nav = node("nav", [node("ul", [shop, sale, plain])]);
    const outside = node("main", []);
    const doc = node("document", [nav, outside]);
    doc.querySelector = (sel) => (sel === ".site-nav" ? nav : null);
    const media = { matches: wideMatches, listeners: [], addEventListener(t, fn) { this.listeners.push(fn); } };
    const win = { matchMedia: () => media };
    shell.bindTouchSubmenus(doc, win);
    function tap(target, pointerType) {
        doc.fire("pointerdown", { pointerType: pointerType || "touch", target });
        let prevented = false;
        nav.fire("click", { target, preventDefault() { prevented = true; } });
        return prevented;
    }
    return { doc, nav, shop, shopLink, sale, saleLink, plainLink, deepLink, outside, media, tap };
}

test("first touch tap on a parent opens its submenu; the second follows the link", () => {
    const p = touchNav(true);
    assert.equal(p.tap(p.shopLink), true);
    assert.equal(p.shop.classList.contains("is-submenu-open"), true);
    assert.equal(p.shopLink.getAttribute("aria-expanded"), "true");
    assert.equal(p.tap(p.shopLink), false, "second tap navigates");
});

test("touch tap opens one submenu at a time and a tap outside or Escape closes it", () => {
    const p = touchNav(true);
    p.tap(p.shopLink);
    p.tap(p.saleLink);
    assert.equal(p.shop.classList.contains("is-submenu-open"), false);
    assert.equal(p.shopLink.getAttribute("aria-expanded"), null);
    assert.equal(p.sale.classList.contains("is-submenu-open"), true);
    p.doc.fire("pointerdown", { pointerType: "touch", target: p.outside });
    assert.equal(p.sale.classList.contains("is-submenu-open"), false);
    p.tap(p.saleLink);
    p.doc.fire("keydown", { key: "Escape", target: p.saleLink });
    assert.equal(p.sale.classList.contains("is-submenu-open"), false);
});

test("links without a submenu, nested parents, mouse and phones are left alone", () => {
    const p = touchNav(true);
    assert.equal(p.tap(p.plainLink), false);
    p.tap(p.shopLink);
    assert.equal(p.tap(p.deepLink), false, "nested levels are already visible in the open panel");
    assert.equal(p.tap(p.saleLink, "mouse"), false);
    const phone = touchNav(false);
    assert.equal(phone.tap(phone.shopLink), false);
});

test("a keyboard Enter after a touch tap is not treated as a tap", () => {
    const p = touchNav(true);
    p.tap(p.plainLink);
    p.doc.fire("keydown", { key: "Enter", target: p.shopLink });
    let prevented = false;
    p.nav.fire("click", { target: p.shopLink, preventDefault() { prevented = true; } });
    assert.equal(prevented, false);
});

test("leaving the wide layout closes an open submenu", () => {
    const p = touchNav(true);
    p.tap(p.shopLink);
    p.media.matches = false;
    p.media.listeners.forEach((fn) => fn());
    assert.equal(p.shop.classList.contains("is-submenu-open"), false);
});
