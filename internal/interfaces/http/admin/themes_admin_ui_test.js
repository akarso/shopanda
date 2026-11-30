"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const ui = require("./dist/themes_admin_ui.js");

function installFakeDocument() {
    const previous = global.document;
    global.document = {
        createElement: function (tag) {
            return {
                tagName: String(tag).toUpperCase(),
                className: "",
                textContent: "",
                alt: "",
                src: "",
                _attrs: {},
                setAttribute: function (k, v) {
                    this._attrs[k] = v;
                },
                getAttribute: function (k) {
                    return Object.prototype.hasOwnProperty.call(this._attrs, k) ? this._attrs[k] : null;
                }
            };
        }
    };
    return function restore() {
        if (previous === undefined) {
            delete global.document;
        } else {
            global.document = previous;
        }
    };
}

function makeBox() {
    const kids = [];
    return {
        get firstChild() {
            return kids.length ? kids[0] : null;
        },
        removeChild: function (n) {
            const i = kids.indexOf(n);
            if (i >= 0) {
                kids.splice(i, 1);
            }
        },
        appendChild: function (n) {
            kids.push(n);
        },
        _kids: kids
    };
}

test("normalizeThemesPayload maps themes and active warning", function () {
    const got = ui.normalizeThemesPayload({
        themes: [
            { code: "default", name: "Default", has_screenshot: true },
            { code: "child", name: "Child", parent: "../default" }
        ],
        active: { code: "gone", warning: "activated theme directory missing; using frontend.theme_path" }
    });
    assert.equal(got.themes.length, 2);
    assert.equal(got.themes[0].has_screenshot, true);
    assert.equal(got.themes[1].parent, "../default");
    assert.equal(got.active.code, "gone");
    assert.match(got.active.warning, /missing/);
});

test("themeCardHTML keeps hostile name out of attributes", function () {
    const hostile = '" onload="alert(1)//';
    const html = ui.themeCardHTML(
        { code: "evil", name: hostile, has_screenshot: true },
        "default",
        { hasSettingsWrite: true }
    );
    // Name is text content only (escText); must not appear as an HTML attribute.
    assert.doesNotMatch(html, /<[^>]*\sonload=/i);
    assert.match(html, /<h3>" onload="alert\(1\)\/\/<\/h3>/);
    assert.match(html, /data-theme-code="evil"/);
    assert.match(html, /data-theme-preview="evil"/);
});

test("themeCardHTML marks active and gates Activate on settings.write", function () {
    const active = ui.themeCardHTML(
        { code: "default", name: "Default", has_screenshot: false },
        "default",
        { hasSettingsWrite: true }
    );
    assert.match(active, /Active/);
    assert.doesNotMatch(active, /theme-activate-btn/);

    const inactive = ui.themeCardHTML(
        { code: "child", name: "Child", parent: "../default", has_screenshot: true },
        "default",
        { hasSettingsWrite: true }
    );
    assert.match(inactive, /data-theme-code="child"/);
    assert.match(inactive, /Activate/);
    assert.match(inactive, /data-theme-preview="child"/);

    const readOnly = ui.themeCardHTML(
        { code: "child", name: "Child", has_screenshot: false },
        "default",
        { hasSettingsWrite: false }
    );
    assert.doesNotMatch(readOnly, /theme-activate-btn/);
    assert.match(readOnly, /Read only/);
});

test("applyPreviewImage sets alt via DOM property without onload attribute", function () {
    const restore = installFakeDocument();
    try {
        const box = makeBox();
        const hostile = '" onload="alert(1)//';
        const img = ui.applyPreviewImage(box, "blob:fake", hostile);
        assert.ok(img);
        assert.equal(img.getAttribute("onload"), null);
        assert.equal(img.alt, hostile + " screenshot");
        assert.equal(img.src, "blob:fake");
        assert.equal(box._kids.length, 1);
        assert.equal(box._kids[0], img);
    } finally {
        restore();
    }
});

test("setPreviewFallback replaces loading text", function () {
    const restore = installFakeDocument();
    try {
        const box = makeBox();
        const loading = document.createElement("div");
        loading.className = "theme-card-fallback";
        loading.textContent = "Loading…";
        box.appendChild(loading);
        ui.setPreviewFallback(box, "Preview unavailable");
        assert.equal(box._kids.length, 1);
        assert.equal(box._kids[0].textContent, "Preview unavailable");
    } finally {
        restore();
    }
});

test("themesGridHTML empty catalog", function () {
    const html = ui.themesGridHTML([], "default", { hasSettingsWrite: true });
    assert.match(html, /No themes found/);
});

test("load gate drops stale store", function () {
    const gate = ui.newThemesLoadGate();
    const first = gate.start("store-a");
    const second = gate.start("store-b");
    assert.equal(first.isCurrent("store-a"), false);
    assert.equal(second.isCurrent("store-b"), true);
    assert.equal(second.isCurrent("store-a"), false);
});

test("headerContextChangeRequiresRemount skips themes path only", function () {
    assert.equal(ui.headerContextChangeRequiresRemount("/admin/appearance/themes"), false);
    assert.equal(ui.headerContextChangeRequiresRemount("/admin/settings"), true);
});

test("index.html wires Appearance Themes and script order", function () {
    const indexSrc = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
    assert.match(indexSrc, /Appearance/);
    assert.match(indexSrc, /href="\/admin\/appearance\/themes"/);
    assert.match(indexSrc, /themes_admin_ui\.js/);
    const uiPos = indexSrc.indexOf('src="/admin/themes_admin_ui.js"');
    const adminPos = indexSrc.indexOf('src="/admin/admin.js"');
    assert.ok(uiPos >= 0 && adminPos > uiPos);
});
