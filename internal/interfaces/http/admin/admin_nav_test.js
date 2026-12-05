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
