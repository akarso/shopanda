// settings_scope_ui.js: what a settings page configures (PR-1971b). One
// wording for the scope banner, the badge legend, the field badges and the
// form note, on every page that uses them (Settings, Shipping, Payments,
// Tax, Localization). Loaded before admin.js.
(function (root) {
    "use strict";

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    var BADGES = {
        store: { cls: "settings-scope-badge-store", label: "Store override" },
        translatable: { cls: "settings-scope-badge-translatable", label: "Per language" },
        global: { cls: "settings-scope-badge-global", label: "Shop-wide" }
    };

    // badgeHTML is a field's scope badge. Shop-wide is the default and is
    // hidden by CSS (PR-1316); the legend says unmarked fields are shop-wide.
    function badgeHTML(scope) {
        var badge = BADGES[scope] || BADGES.global;
        return ' <span class="settings-scope-badge ' + badge.cls + '">' + badge.label + "</span>";
    }

    // legendHTML explains the badges once per page.
    function legendHTML() {
        return '<p class="settings-scope-note settings-scope-legend">Settings apply to the whole shop. ' +
            "Fields marked <strong>Store override</strong> can be set differently for one store: pick the store in the header switcher. " +
            "Fields marked <strong>Per language</strong> have one value for each language. " +
            "Unmarked fields are shop-wide and cannot be set per store.</p>";
    }

    // bannerHTML says which level the page edits. scope: {storeID,
    // storeName, language, currency}.
    function bannerHTML(scope) {
        scope = scope || {};
        var meta = "";
        if (scope.language) {
            meta += " Language: <strong>" + esc(scope.language) + "</strong>.";
        }
        if (scope.currency) {
            meta += " Currency: <strong>" + esc(scope.currency) + "</strong>.";
        }
        if (scope.storeID) {
            return "<p>You are editing the value for store <strong>" + esc(scope.storeName || scope.storeID) +
                "</strong>. Fields marked Store override save for this store; the others stay shop-wide." + meta +
                " To edit another store, pick it in the header switcher.</p>";
        }
        return "<p>You are editing the shop-wide value." + meta +
            " To set a different value for one store, pick the store in the header switcher.</p>";
    }

    // formNoteHTML is the note under one form: where its fields save.
    function formNoteHTML(hasStoreOverride, storeID) {
        if (hasStoreOverride) {
            if (storeID) {
                return '<p class="settings-scope-note">Fields marked Store override save for this store only.</p>';
            }
            return '<p class="settings-scope-note">No store is picked, so fields marked Store override save the shop-wide value.</p>';
        }
        return '<p class="settings-scope-note">These fields are shop-wide: one value for every store.</p>';
    }

    // STORES_INTRO heads Store → Stores, the one place for store details.
    var STORES_INTRO = "Each store is one storefront: its web address, language(s), currency and country. " +
        "A change here applies only to that store.";

    // storeDetailsMovedHTML replaces the old Settings → Store form; link is
    // the HTML of a link to Store → Stores.
    function storeDetailsMovedHTML(link) {
        return '<p class="settings-scope-note settings-store-details-moved">Store details (name, web address, country, languages, currency) are on ' +
            link + ".</p>";
    }

    var api = {
        badgeHTML: badgeHTML,
        legendHTML: legendHTML,
        bannerHTML: bannerHTML,
        formNoteHTML: formNoteHTML,
        STORES_INTRO: STORES_INTRO,
        storeDetailsMovedHTML: storeDetailsMovedHTML
    };

    root.ShopandaSettingsScope = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
