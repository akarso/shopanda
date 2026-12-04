const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("fs");
const path = require("path");

function installBoot() {
    const html = fs.readFileSync(path.join(__dirname, "dist/index.html"), "utf8");
    const boot = html.match(/window\.ShopandaAdminThemeBoot = function \(stored, systemDark\) \{[\s\S]*?\};/);
    const colors = html.match(/window\.ShopandaAdminThemeColor = \{[^}]*\};/);
    if (!boot || !colors) {
        throw new Error("inline scheme boot missing");
    }
    eval(boot[0].replace("window.", "global."));
    eval(colors[0].replace("window.", "global."));
}

function load() {
    installBoot();
    const resolved = require.resolve("./dist/admin_theme.js");
    delete require.cache[resolved];
    return require(resolved);
}

function install(opts) {
    opts = opts || {};
    const store = {};
    const listeners = [];
    const storageListeners = [];
    const value = { textContent: "" };
    const button = {
        textContent: "",
        attrs: {},
        setAttribute(name, value) { this.attrs[name] = value; },
        getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
        removeAttribute(name) { delete this.attrs[name]; },
        addEventListener(type, fn) { this["on" + type] = fn; }
    };
    const main = { focusCount: 0, focus() { this.focusCount += 1; } };
    const skip = {
        attrs: {},
        setAttribute(name, value) { this.attrs[name] = value; },
        getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
        addEventListener(type, fn) { this["on" + type] = fn; }
    };
    const meta = { content: "", setAttribute(name, value) { if (name === "content") this.content = value; } };
    const rootEl = {
        theme: "light",
        setAttribute(name, value) { if (name === "data-theme") this.theme = value; },
        getAttribute(name) { return name === "data-theme" ? this.theme : null; }
    };
    global.addEventListener = function (type, fn) {
        if (type === "storage") storageListeners.push(fn);
    };
    global.localStorage = {
        getItem(key) {
            if (opts.throwStorage) throw new Error("denied");
            return Object.prototype.hasOwnProperty.call(store, key) ? store[key] : null;
        },
        setItem(key, stored) {
            if (opts.throwStorage) throw new Error("denied");
            store[key] = String(stored);
        },
        removeItem(key) {
            if (opts.throwStorage) throw new Error("denied");
            delete store[key];
        }
    };
    global.matchMedia = function () {
        const mq = { matches: !!opts.systemDark };
        if (opts.legacyMedia) {
            mq.addListener = function (fn) { listeners.push(fn); };
            return mq;
        }
        mq.addEventListener = function (type, fn) {
            if (type === "change") listeners.push(fn);
        };
        return mq;
    };
    global.document = {
        documentElement: rootEl,
        querySelector(sel) {
            if (sel === 'meta[name="theme-color"]') return meta;
            if (sel === ".admin-skip") return skip;
            return null;
        },
        getElementById(id) {
            if (opts.missingToggle && (id === "admin-theme-toggle" || id === "admin-theme-value")) return null;
            if (id === "admin-theme-toggle") return button;
            if (id === "admin-theme-value") return value;
            if (id === "admin-content") return main;
            return null;
        }
    };
    return {
        store: store,
        button: button,
        value: value,
        meta: meta,
        rootEl: rootEl,
        listeners: listeners,
        storageListeners: storageListeners,
        main: main,
        skip: skip,
        opts: opts
    };
}

function event(type, key) {
    return {
        type: type,
        key: key || "",
        defaultPrevented: false,
        preventDefault() { this.defaultPrevented = true; }
    };
}

test.afterEach(() => {
    delete global.document;
    delete global.localStorage;
    delete global.matchMedia;
    delete global.addEventListener;
});

test("the head boot is the only resolve rule", () => {
    const html = fs.readFileSync(path.join(__dirname, "dist/index.html"), "utf8");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin_theme.js"), "utf8");
    assert.equal((html.match(/window\.ShopandaAdminThemeBoot\s*=/g) || []).length, 1);
    assert.match(src, /ShopandaAdminThemeBoot\(stored, !!systemDark\)/);
    assert.equal(/ShopandaAdminThemeBoot\s*=/.test(src), false);
    const ui = load();
    assert.equal(ui.resolveAdminTheme("dark", false), "dark");
    assert.equal(ui.resolveAdminTheme(null, true), "dark");
});

test("a stored choice wins and an empty choice follows the system", () => {
    const ui = load();
    assert.equal(ui.resolveAdminTheme("light", true), "light");
    assert.equal(ui.resolveAdminTheme("dark", false), "dark");
    assert.equal(ui.resolveAdminTheme(null, true), "dark");
    assert.equal(ui.resolveAdminTheme(null, false), "light");
    assert.equal(ui.resolveAdminTheme("other", true), "dark");
    assert.equal(ui.schemeMode("light"), "light");
    assert.equal(ui.schemeMode(null), "system");
    assert.equal(ui.nextSchemeMode("light"), "dark");
    assert.equal(ui.nextSchemeMode("dark"), "system");
    assert.equal(ui.nextSchemeMode("system"), "light");
});

test("the control cycles Light, Dark, and System without an action name", () => {
    const ui = load();
    const env = install({ systemDark: true });
    ui.bootAdminTheme();
    assert.equal(env.rootEl.theme, "dark");
    assert.equal(env.value.textContent, "System");
    assert.equal(env.button.attrs["aria-pressed"], undefined);
    assert.equal(env.button.attrs["aria-label"], undefined);
    assert.equal(env.meta.content, "#101418");

    ui.toggleAdminTheme();
    assert.equal(env.store[ui.STORAGE_KEY], "light");
    assert.equal(env.rootEl.theme, "light");
    assert.equal(env.value.textContent, "Light");
    assert.equal(env.meta.content, "#f4f6f8");

    ui.toggleAdminTheme();
    assert.equal(env.store[ui.STORAGE_KEY], "dark");
    assert.equal(env.value.textContent, "Dark");
    assert.equal(env.rootEl.theme, "dark");

    ui.toggleAdminTheme();
    assert.equal(env.store[ui.STORAGE_KEY], undefined);
    assert.equal(env.value.textContent, "System");
    assert.equal(env.rootEl.theme, "dark");

    env.listeners[0]();
    assert.equal(env.value.textContent, "System");
    assert.equal(env.rootEl.theme, "dark");
});

test("a system change applies only when the choice is System", () => {
    const ui = load();
    const env = install({ systemDark: false });
    ui.bootAdminTheme();
    assert.equal(env.rootEl.theme, "light");
    global.matchMedia = function () {
        return { matches: true, addEventListener() {} };
    };
    env.listeners[0]();
    assert.equal(env.rootEl.theme, "dark");
    assert.equal(env.value.textContent, "System");

    ui.toggleAdminTheme();
    global.matchMedia = function () {
        return { matches: false, addEventListener() {} };
    };
    env.listeners[0]();
    assert.equal(env.store[ui.STORAGE_KEY], "light");
    assert.equal(env.rootEl.theme, "light");
});

test("private mode still updates the page, and a later bind paints the control", () => {
    const ui = load();
    const env = install({ throwStorage: true, systemDark: true, missingToggle: true });
    ui.bootAdminTheme();
    assert.equal(env.rootEl.theme, "dark");
    assert.equal(env.value.textContent, "");

    env.opts.missingToggle = false;
    ui.bindAdminThemeToggle();
    assert.equal(env.value.textContent, "System");
    ui.toggleAdminTheme();
    assert.equal(env.rootEl.theme, "light");
    assert.equal(env.value.textContent, "Light");
    assert.equal(env.store[ui.STORAGE_KEY], undefined);
});

test("legacy matchMedia and another tab stay in sync", () => {
    const ui = load();
    const env = install({ systemDark: false, legacyMedia: true });
    ui.bootAdminTheme();
    assert.equal(env.listeners.length, 1);
    env.store[ui.STORAGE_KEY] = "dark";
    env.storageListeners[0]({ key: ui.STORAGE_KEY });
    assert.equal(env.rootEl.theme, "dark");
    assert.equal(env.value.textContent, "Dark");
    env.storageListeners[0]({ key: "other" });
    assert.equal(env.value.textContent, "Dark");
});

test("skip activation focuses main when the hash is already the target", () => {
    const ui = load();
    const env = install();
    ui.bindAdminSkipLink();
    const click = event("click");
    env.skip.onclick(click);
    assert.equal(click.defaultPrevented, true);
    assert.equal(env.main.focusCount, 1);

    const again = event("keydown", "Enter");
    env.skip.onkeydown(again);
    assert.equal(again.defaultPrevented, true);
    assert.equal(env.main.focusCount, 2);

    const space = event("keydown", " ");
    env.skip.onkeydown(space);
    assert.equal(space.defaultPrevented, true);
    assert.equal(env.main.focusCount, 3);

    const other = event("keydown", "Tab");
    env.skip.onkeydown(other);
    assert.equal(other.defaultPrevented, false);
    assert.equal(env.main.focusCount, 3);
});
