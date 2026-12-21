const test = require("node:test");
const assert = require("node:assert/strict");
const scope = require("./dist/settings_scope_ui.js");

// PR-1971b: one wording for what a settings page configures.
test("banner says which level is edited", () => {
    const shop = scope.bannerHTML({});
    assert.match(shop, /You are editing the shop-wide value\./);
    assert.match(shop, /pick the store in the header switcher/);
    const store = scope.bannerHTML({ storeID: "s1", storeName: "Polska", language: "pl", currency: "PLN" });
    assert.match(store, /You are editing the value for store <strong>Polska<\/strong>\. Fields marked Store override save for this store; the others stay shop-wide\./);
    assert.match(store, /Language: <strong>pl<\/strong>\. Currency: <strong>PLN<\/strong>\./);
    assert.match(scope.bannerHTML({ storeID: "s1" }), /store <strong>s1<\/strong>/, "falls back to the id");
    assert.match(scope.bannerHTML({ storeID: "s1", storeName: "<i>x</i>" }), /&lt;i&gt;x&lt;\/i&gt;/);
});

test("legend explains every badge", () => {
    const legend = scope.legendHTML();
    assert.match(legend, /^<p class="settings-scope-note settings-scope-legend">Settings apply to the whole shop\./);
    assert.match(legend, /<strong>Store override<\/strong> can be set differently for one store: pick the store in the header switcher/);
    assert.match(legend, /<strong>Per language<\/strong> have one value for each language/);
    assert.match(legend, /Unmarked fields are shop-wide and cannot be set per store\./);
});

test("badges use the legend's words", () => {
    assert.equal(scope.badgeHTML("store"), ' <span class="settings-scope-badge settings-scope-badge-store">Store override</span>');
    assert.equal(scope.badgeHTML("translatable"), ' <span class="settings-scope-badge settings-scope-badge-translatable">Per language</span>');
    assert.equal(scope.badgeHTML("global"), ' <span class="settings-scope-badge settings-scope-badge-global">Shop-wide</span>');
    assert.equal(scope.badgeHTML("bogus"), scope.badgeHTML("global"));
});

test("form note says where the fields save", () => {
    assert.match(scope.formNoteHTML(true, "s1"), /save for this store only/);
    assert.match(scope.formNoteHTML(true, ""), /No store is picked, so fields marked Store override save the shop-wide value/);
    assert.match(scope.formNoteHTML(false, "s1"), /shop-wide: one value for every store/);
});

test("Stores intro and the Settings pointer", () => {
    assert.equal(scope.STORES_INTRO, "Each store is one storefront: its web address, language(s), currency and country. A change here applies only to that store.");
    assert.equal(scope.storeDetailsMovedHTML('<a href="/admin/store">Store → Stores</a>'),
        '<p class="settings-scope-note settings-store-details-moved">Store details (name, web address, country, languages, currency) are on <a href="/admin/store">Store → Stores</a>.</p>');
});
