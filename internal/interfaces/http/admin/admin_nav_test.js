const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/admin_nav.js");
    delete require.cache[resolved];
    return require(resolved);
}

test("sidebar mode: drawer up to 640px whatever is stored", () => {
    const nav = load();
    assert.equal(nav.resolveSidebarMode(null, 390), "drawer");
    assert.equal(nav.resolveSidebarMode("expanded", 640), "drawer");
    assert.equal(nav.resolveSidebarMode("rail", 640), "drawer");
});

test("sidebar mode: rail by default from 641 to 1023px, expanded from 1024px", () => {
    const nav = load();
    assert.equal(nav.resolveSidebarMode(null, 641), "rail");
    assert.equal(nav.resolveSidebarMode(null, 1023), "rail");
    assert.equal(nav.resolveSidebarMode(null, 1024), "expanded");
    assert.equal(nav.resolveSidebarMode("bogus", 1440), "expanded");
});

test("sidebar mode: a stored choice wins above 640px", () => {
    const nav = load();
    assert.equal(nav.resolveSidebarMode("rail", 1440), "rail");
    assert.equal(nav.resolveSidebarMode("expanded", 800), "expanded");
});

test("open groups: the current page's group is always open", () => {
    const nav = load();
    const all = ["sales", "catalog", "settings"];
    assert.deepEqual(nav.resolveOpenGroups(null, "catalog", all), ["catalog"]);
    assert.deepEqual(nav.resolveOpenGroups([], "", all), []);
    assert.deepEqual(nav.resolveOpenGroups(["sales"], "catalog", all), ["sales", "catalog"]);
    assert.deepEqual(nav.resolveOpenGroups(["sales", "sales"], "sales", all), ["sales"]);
});

test("open groups: unknown stored ids are dropped", () => {
    const nav = load();
    assert.deepEqual(nav.resolveOpenGroups(["gone", "settings"], "", ["sales", "settings"]), ["settings"]);
    assert.deepEqual(nav.resolveOpenGroups("not-a-list", "", ["sales"]), []);
});

test("toggleGroup adds and removes without mutating the input", () => {
    const nav = load();
    const before = ["sales"];
    assert.deepEqual(nav.toggleGroup(before, "catalog"), ["sales", "catalog"]);
    assert.deepEqual(nav.toggleGroup(before, "sales"), []);
    assert.deepEqual(before, ["sales"]);
});

test("parseStoredGroups tolerates missing and broken values", () => {
    const nav = load();
    assert.equal(nav.parseStoredGroups(null), null);
    assert.equal(nav.parseStoredGroups("{oops"), null);
    assert.equal(nav.parseStoredGroups("{\"a\":1}"), null);
    assert.deepEqual(nav.parseStoredGroups("[\"sales\",3]"), ["sales"]);
});

test("scopeSummary joins the parts that are set", () => {
    const nav = load();
    assert.equal(nav.scopeSummary("Shopanda Demo", "pl", "PLN"), "Shopanda Demo · pl · PLN");
    assert.equal(nav.scopeSummary("", "pl", ""), "pl");
    assert.equal(nav.scopeSummary("", "", ""), "Scope");
});

// PR-1906f: exactly one sidebar entry is current.
function sidebarHrefs() {
    const html = require("node:fs").readFileSync(require("node:path").join(__dirname, "dist", "index.html"), "utf8");
    const nav = html.slice(html.indexOf('<nav aria-label="Admin">'), html.indexOf("</nav>"));
    return Array.from(nav.matchAll(/<a href="(\/admin[^"#]*)" data-link/g), (m) => m[1]);
}

test("currentNavHref picks the longest matching sidebar path", () => {
    const nav = load();
    const hrefs = sidebarHrefs();
    const cases = {
        "/admin/settings/store-addresses/billing": "/admin/settings/store-addresses",
        "/admin/store": "/admin/store",
        "/admin/store/abc-123/edit": "/admin/store",
        "/admin/customers/groups": "/admin/customers/groups",
        "/admin/customers/groups/new": "/admin/customers/groups",
        "/admin/customers/back-in-stock": "/admin/customers/back-in-stock",
        "/admin/customers/42": "/admin/customers",
        "/admin/integrations/webhooks": "/admin/integrations",
        "/admin/products/123": "/admin/products",
        "/admin/products/new": "/admin/products",
        "/admin/settings/tax": "/admin/settings/tax",
        "/admin/settings": "/admin/settings",
        "/admin/settings/store-information": "/admin/settings/store-information",
        "/admin/catalog/categories-old": "",
        "/admin/productsx": "",
        "/admin": ""
    };
    for (const [path, want] of Object.entries(cases)) {
        assert.equal(nav.currentNavHref(hrefs, path), want, path);
    }
});

test("every sidebar link is the only current entry on its own page", () => {
    const nav = load();
    const hrefs = sidebarHrefs();
    assert.ok(hrefs.length > 40, "scan found " + hrefs.length + " links");
    for (const href of hrefs) {
        assert.equal(nav.currentNavHref(hrefs, href), href, href + " marks itself");
        assert.equal(nav.currentNavHref(hrefs, href + "/detail"), href, href + "/detail");
    }
});

test("markCurrent sets aria-current on one link only", () => {
    const attrs = (href) => {
        const a = { attrs: { href } };
        a.getAttribute = (k) => a.attrs[k];
        a.setAttribute = (k, v) => { a.attrs[k] = v; };
        a.removeAttribute = (k) => { delete a.attrs[k]; };
        return a;
    };
    const links = ["/admin/store", "/admin/store/currencies", "/admin/customers"].map(attrs);
    links[2].setAttribute("aria-current", "page");
    const prev = globalThis.document;
    globalThis.document = { querySelectorAll: () => links };
    try {
        const nav = load();
        assert.equal(nav.markCurrent("/admin/store/currencies"), "/admin/store/currencies");
    } finally {
        globalThis.document = prev;
    }
    assert.deepEqual(links.map((a) => a.attrs["aria-current"] || ""), ["", "page", ""]);
});
