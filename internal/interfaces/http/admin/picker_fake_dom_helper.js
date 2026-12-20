"use strict";

// Test helper (not a test): a small DOM that parses innerHTML into elements
// with attribute selectors and listeners, enough for the admin pickers'
// mount code (PR-1947). Shared by the composition and linked section tests.

function installPickerDOM() {
    function attrsFrom(raw) {
        const attrs = {};
        const re = /([^\s=/]+)(?:="([^"]*)")?/g;
        let match;
        while ((match = re.exec(raw))) {
            if (match[1] === "/") {
                continue;
            }
            attrs[match[1]] = match[2] == null ? "" : match[2];
        }
        return attrs;
    }

    function El(tag) {
        this.tagName = String(tag || "div").toUpperCase();
        this.children = [];
        this.attributes = {};
        this.listeners = {};
        this.parentNode = null;
        this.value = "";
        this.checked = false;
        this.disabled = false;
    }
    El.prototype.setAttribute = function (name, value) {
        this.attributes[name] = String(value);
        if (name === "value") {
            this.value = String(value);
        }
        if (name === "checked") {
            this.checked = true;
        }
        if (name === "disabled") {
            this.disabled = true;
        }
    };
    El.prototype.getAttribute = function (name) {
        return Object.prototype.hasOwnProperty.call(this.attributes, name) ? this.attributes[name] : null;
    };
    El.prototype.appendChild = function (child) {
        child.parentNode = this;
        this.children.push(child);
        return child;
    };
    El.prototype.addEventListener = function (type, fn) {
        this.listeners[type] = this.listeners[type] || [];
        this.listeners[type].push(fn);
    };
    El.prototype.dispatchEvent = function (event) {
        (this.listeners[event.type] || []).forEach(function (fn) { fn(event); });
    };
    El.prototype.focus = function () {
        document.activeElement = this;
    };
    function matches(el, sel) {
        if (sel.charAt(0) !== "[") {
            return false;
        }
        const body = sel.slice(1, -1);
        const eq = body.indexOf("=");
        if (eq === -1) {
            return el.getAttribute(body) != null;
        }
        let value = body.slice(eq + 1);
        if (value.charAt(0) === '"' && value.charAt(value.length - 1) === '"') {
            value = value.slice(1, -1);
        }
        return el.getAttribute(body.slice(0, eq)) === value;
    }
    function walk(el, sel, out) {
        for (let i = 0; i < el.children.length; i++) {
            const child = el.children[i];
            if (matches(child, sel)) {
                out.push(child);
            }
            walk(child, sel, out);
        }
    }
    El.prototype.querySelectorAll = function (sel) {
        const out = [];
        walk(this, sel, out);
        return out;
    };
    El.prototype.querySelector = function (sel) {
        return this.querySelectorAll(sel)[0] || null;
    };
    function parseHTML(html) {
        const root = [];
        const stack = [{ children: root }];
        const re = /<\/?([a-zA-Z0-9-]+)([^>]*)>/g;
        let match;
        while ((match = re.exec(html))) {
            const tag = match[1].toLowerCase();
            const closing = html.charAt(match.index + 1) === "/";
            if (closing) {
                if (stack.length > 1) {
                    const done = stack.pop();
                    // Keep the element's inner markup readable (children are
                    // already parsed, so this does not re-parse).
                    done._html = html.slice(done._start, match.index);
                }
                continue;
            }
            const el = new El(tag);
            const attrs = attrsFrom(match[2] || "");
            Object.keys(attrs).forEach(function (name) {
                el.setAttribute(name, attrs[name]);
            });
            const parent = stack[stack.length - 1];
            parent.children.push(el);
            el.parentNode = parent.tagName ? parent : null;
            const selfClose = tag === "input" || /\/\s*$/.test(match[2] || "");
            if (!selfClose) {
                el._start = re.lastIndex;
                stack.push(el);
            }
        }
        return root;
    }
    Object.defineProperty(El.prototype, "innerHTML", {
        get() {
            return this._html || "";
        },
        set(html) {
            this._html = String(html == null ? "" : html);
            this.children = parseHTML(this._html);
            for (let i = 0; i < this.children.length; i++) {
                this.children[i].parentNode = this;
            }
        }
    });

    const document = {
        activeElement: null,
        body: null,
        createElement(tag) {
            return new El(tag);
        }
    };
    document.body = document.createElement("body");
    document.activeElement = document.body;
    global.document = document;
}

async function waitFor(fn) {
    for (let i = 0; i < 30; i++) {
        const found = fn();
        if (found) {
            return found;
        }
        await new Promise(function (resolve) { setImmediate(resolve); });
    }
    return null;
}

// pagerButton finds a shared-pager button (PR-1918h) by its text: "First",
// "Previous", "Next", "Last" or a page number.
function pagerButton(host, label) {
    return host.querySelectorAll("[data-pager-page]").find(function (b) { return b.innerHTML === String(label); }) || null;
}

module.exports = { installPickerDOM, waitFor, pagerButton };
