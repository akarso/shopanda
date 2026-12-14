"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/admin_password_toggle.js");
    delete require.cache[resolved];
    return require(resolved);
}

// Minimal fake DOM for password toggle tests (no jsdom in this repo).
function makeElement(tag) {
    const el = {
        tagName: tag.toUpperCase(),
        attrs: {},
        children: [],
        parentNode: null,
        listeners: {},
        textContent: "",
        className: "",
        form: null,
        get id() { return this.attrs.id || ""; },
        set id(v) { this.attrs.id = String(v); },
        get type() { return this.attrs.type || ""; },
        set type(v) { this.attrs.type = String(v); },
        getAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n) ? this.attrs[n] : null; },
        setAttribute(n, v) { this.attrs[n] = String(v); },
        hasAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n); },
        addEventListener(type, fn) { (this.listeners[type] = this.listeners[type] || []).push(fn); },
        dispatch(type) { (this.listeners[type] || []).forEach((fn) => fn({ type, target: this })); },
        appendChild(child) { child.parentNode = this; this.children.push(child); return child; },
        insertBefore(child, ref) {
            child.parentNode = this;
            const i = ref ? this.children.indexOf(ref) : -1;
            if (i < 0) { this.children.push(child); } else { this.children.splice(i, 0, child); }
            return child;
        },
        get nextSibling() {
            if (!this.parentNode) { return null; }
            const s = this.parentNode.children;
            return s[s.indexOf(this) + 1] || null;
        },
        closest(sel) {
            for (let n = this; n; n = n.parentNode) {
                if (n.tagName && n.tagName.toLowerCase() === sel) { return n; }
            }
            return null;
        },
        querySelectorAll(sel) {
            const out = [];
            const walk = (n) => n.children.forEach((c) => {
                if (sel.indexOf('input[type="password"]') === 0 && c.tagName === "INPUT" && c.attrs.type === "password" &&
                    (sel.indexOf(":not([data-password-toggle])") < 0 || !c.hasAttribute("data-password-toggle"))) {
                    out.push(c);
                }
                walk(c);
            });
            walk(this);
            return out;
        },
    };
    return el;
}

function makeDocument() {
    const doc = makeElement("#document");
    doc.createElement = makeElement;
    doc.body = doc.appendChild(makeElement("body"));
    return doc;
}


function passwordField(doc, form) {
    const label = doc.createElement("label");
    label.textContent = "Password";
    const input = doc.createElement("input");
    input.setAttribute("type", "password");
    input.setAttribute("name", "password");
    input.form = form || null;
    label.appendChild(input);
    (form || doc.body).appendChild(label);
    return { label, input };
}

test("enhance adds one button after the label; the field stays masked", () => {
    const toggle = load();
    const doc = makeDocument();
    const { label, input } = passwordField(doc);
    toggle.enhanceAll(doc, doc);
    toggle.enhanceAll(doc, doc);
    const buttons = doc.body.children.filter((c) => c.tagName === "BUTTON");
    assert.equal(buttons.length, 1);
    const button = buttons[0];
    assert.equal(label.nextSibling, button, "button sits after the label, not inside it");
    assert.equal(input.getAttribute("type"), "password");
    assert.equal(button.getAttribute("type"), "button");
    assert.equal(button.getAttribute("aria-label"), "Show password");
    assert.equal(button.getAttribute("aria-pressed"), "false");
    assert.ok(input.id, "input gets an id");
    assert.equal(button.getAttribute("aria-controls"), input.id);
});

test("clicking the button shows and hides the password", () => {
    const toggle = load();
    const doc = makeDocument();
    const { input } = passwordField(doc);
    const button = toggle.enhance(doc, input);
    button.dispatch("click");
    assert.equal(input.getAttribute("type"), "text");
    assert.equal(button.getAttribute("aria-pressed"), "true");
    button.dispatch("click");
    assert.equal(input.getAttribute("type"), "password");
    assert.equal(button.getAttribute("aria-pressed"), "false");
});

test("submitting the form masks the password again", () => {
    const toggle = load();
    const doc = makeDocument();
    const form = doc.body.appendChild(doc.createElement("form"));
    const { input } = passwordField(doc, form);
    const button = toggle.enhance(doc, input);
    button.dispatch("click");
    form.dispatch("submit");
    assert.equal(input.getAttribute("type"), "password");
    assert.equal(button.getAttribute("aria-pressed"), "false");
});

test("an existing id is kept", () => {
    const toggle = load();
    const doc = makeDocument();
    const { input } = passwordField(doc);
    input.id = "smtp-password";
    const button = toggle.enhance(doc, input);
    assert.equal(input.id, "smtp-password");
    assert.equal(button.getAttribute("aria-controls"), "smtp-password");
});

test("admin: password fields rendered later get the button too", () => {
    const toggle = load();
    const doc = makeDocument();
    let callback = null;
    const win = {
        MutationObserver: function (fn) {
            callback = fn;
            this.observe = function (target, opts) {
                assert.equal(target, doc.body);
                assert.equal(opts.childList, true);
                assert.equal(opts.subtree, true);
            };
        },
    };
    toggle.bind(doc, win);
    const { input } = passwordField(doc);
    assert.equal(input.hasAttribute("data-password-toggle"), false);
    callback([]);
    assert.equal(input.hasAttribute("data-password-toggle"), true);
});
