"use strict";

// PR-2236: storefront scripts show their text in the page language from the
// <script type="application/json" id="i18n"> block (theme script_messages).
const test = require("node:test");
const assert = require("node:assert/strict");

const THEME_JS = "../../../../themes/default/static/js/";

function fresh(name) {
    const resolved = require.resolve(THEME_JS + name);
    delete require.cache[resolved];
    return require(resolved);
}

function docWith(json) {
    return {
        getElementById(id) {
            return id === "i18n" && json !== null ? { textContent: json } : null;
        },
    };
}

test("t returns the page's translation, else the msgid", () => {
    const i18n = fresh("i18n.js");
    const tr = i18n.create(docWith('{"Close":"Zamknij"}'));
    assert.equal(tr.t("Close"), "Zamknij");
    assert.equal(tr.t("Next image"), "Next image");
});

test("placeholders are filled once; unknown ones stay", () => {
    const i18n = fresh("i18n.js");
    const tr = i18n.create(docWith('{"Image {n} of {total}":"Zdjęcie {n} z {total}"}'));
    assert.equal(tr.t("Image {n} of {total}", { n: 2, total: "{n}" }), "Zdjęcie 2 z {n}");
    assert.equal(tr.t("Hi {name}", {}), "Hi {name}");
});

test("a missing, broken or odd block gives the msgid", () => {
    const i18n = fresh("i18n.js");
    for (const json of [null, "", "{not json", "[1,2]", '{"Close":7}']) {
        assert.equal(i18n.create(docWith(json)).t("Close"), "Close", String(json));
    }
    assert.equal(i18n.create(null).t("Close"), "Close");
});

test("the global helper reads the page once, lazily", () => {
    const i18n = fresh("i18n.js");
    let reads = 0;
    global.document = {
        getElementById(id) {
            reads++;
            return id === "i18n" ? { textContent: '{"Close":"Zamknij"}' } : null;
        },
    };
    try {
        assert.equal(reads, 0);
        assert.equal(i18n.t("Close"), "Zamknij");
        assert.equal(i18n.t("Close"), "Zamknij");
        assert.equal(reads, 1);
    } finally {
        delete global.document;
    }
});

test("theme scripts use the helper when it is on the page", () => {
    global.ShopandaI18n = fresh("i18n.js").create(docWith('{"Show password":"Pokaż hasło"}'));
    try {
        const toggle = fresh("password-toggle.js");
        const button = { attrs: {}, setAttribute(n, v) { this.attrs[n] = v; }, addEventListener() {} };
        const label = { parentNode: { insertBefore() {} }, nextSibling: null };
        const input = {
            id: "p", form: null, attrs: {},
            hasAttribute() { return false; },
            setAttribute(n, v) { this.attrs[n] = v; },
            getAttribute(n) { return this.attrs[n]; },
            closest() { return label; },
        };
        toggle.enhance({ createElement: () => button }, input);
        assert.equal(button.textContent, "Pokaż hasło");
        assert.equal(button.attrs["aria-label"], "Pokaż hasło");
    } finally {
        delete global.ShopandaI18n;
    }
});
