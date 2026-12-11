// price_currency_admin_ui.js — Settings → Store: price rows in another
// currency than the store (Phase 19 PR-1972). Pure helpers; admin.js wires them.
(function (root) {
    "use strict";

    var SKIP_REASON = "the same variant already has another price for that store";

    function escText(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function num(v) {
        var n = Number(v);
        return isFinite(n) && n > 0 ? Math.floor(n) : 0;
    }

    function rowsWord(n) {
        return n === 1 ? "1 price row" : n + " price rows";
    }

    function rowsAre(n) {
        return rowsWord(n) + (n === 1 ? " is" : " are");
    }

    function currencyList(mix) {
        var rows = mix && Array.isArray(mix.currencies) ? mix.currencies : [];
        var parts = [];
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            var text = escText(row.currency) + ": " + num(row.rows);
            if (num(row.global_rows) > 0) {
                text += " (" + num(row.store_rows) + " for this store, " + num(row.global_rows) + " global)";
            }
            parts.push(text);
        }
        return parts.join(", ");
    }

    // warningHTML returns "" when every price row is in the store currency.
    function warningHTML(mix, canWrite) {
        var total = num(mix && mix.total_rows);
        if (total === 0) {
            return "";
        }
        var currency = escText(mix.store_currency);
        var movable = num(mix.movable_rows);
        var html = '<div class="admin-alert admin-alert-warning" role="alert">' +
            "<p><strong>" + rowsAre(total) + " not in " + currency + ", the store currency.</strong> " +
            currencyList(mix) + ". Add to cart refuses a price in another currency.</p>";
        if (total > movable) {
            html += "<p>" + rowsWord(total - movable) + " cannot be moved because " + SKIP_REASON +
                ". Fix those on the product.</p>";
        }
        if (canWrite && movable > 0) {
            html += '<p><button type="button" id="price-currency-relabel">Move these prices to ' + currency + "</button></p>";
        }
        return html + "</div>";
    }

    function confirmText(mix) {
        var movable = num(mix && mix.movable_rows);
        var currency = String(mix && mix.store_currency || "");
        var text = "Change the currency of " + rowsWord(movable) + " to " + currency + "? " +
            "Amounts stay the same; no exchange rate is applied.";
        var skipped = num(mix && mix.total_rows) - movable;
        if (skipped > 0) {
            text += " " + rowsAre(skipped) + " left unchanged because " + SKIP_REASON + ".";
        }
        return text;
    }

    function resultText(res) {
        var moved = num(res && res.moved);
        var currency = String(res && res.currency || "");
        var text = "Moved " + rowsWord(moved) + " to " + currency + ".";
        var skipped = num(res && res.skipped);
        if (skipped > 0) {
            var skus = res && Array.isArray(res.skipped_skus) ? res.skipped_skus : [];
            text += " Skipped " + rowsWord(skipped);
            if (skus.length > 0) {
                text += " (for example SKU " + skus.join(", ") + ")";
            }
            text += ": " + SKIP_REASON + ". Fix them on the product.";
        }
        return text;
    }

    function mixURL(storeID) {
        return "/admin/stores/" + encodeURIComponent(storeID) + "/price-currency";
    }

    function relabelURL(storeID) {
        return mixURL(storeID) + "/relabel";
    }

    var api = {
        warningHTML: warningHTML,
        confirmText: confirmText,
        resultText: resultText,
        mixURL: mixURL,
        relabelURL: relabelURL
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaPriceCurrencyAdminUI = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
