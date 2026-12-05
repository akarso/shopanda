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
