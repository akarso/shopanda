// bulk_prices_grid.js: the Bulk Prices screen as a paged grid with one Save
// (PR-1972b). One request per page (GET /admin/prices) carries each row's
// price and scope; SKU and product filters and paging run on the server.
// Save changes sends only the changed rows in one request
// (PUT /admin/prices/batch), all or nothing. The editing, the save bar and
// the ask before paging come from ShopandaAdminEditGrid (admin_edit_grid.js);
// this file is the price columns and rules. Loaded before admin.js.
(function (root) {
    "use strict";

    function edit() {
        return root.ShopandaAdminEditGrid;
    }

    function esc(value) {
        return edit().esc(value);
    }

    function hasFallback(row) {
        return !!(row.global_fallback && row.global_fallback.amount != null);
    }

    function scopeBadgeHTML(row) {
        if (row.price_scope === "store") {
            return '<span class="settings-scope-badge settings-scope-badge-store">Store override</span>';
        }
        if (row.price_scope === "global") {
            return '<span class="settings-scope-badge settings-scope-badge-global">Global</span>';
        }
        var html = '<span class="settings-scope-badge settings-scope-badge-draft">Unset</span>';
        if (hasFallback(row)) {
            html += ' <span class="settings-scope-note">Global fallback ' + esc(String(row.global_fallback.amount)) + "</span>";
        }
        return html;
    }

    // settle: empty restores the loaded price, and so does 0 over a non-zero
    // price (a real 0 stays on a row that was 0 or had no price).
    function settle(loaded, v) {
        if (/^\d+$/.test(v) && Number(v) === 0 && loaded !== "" && Number(loaded) !== 0) {
            return loaded;
        }
        return edit().restoreEmpty(loaded, v);
    }

    // saveBody is the batch request: only the changed rows.
    function saveBody(state, scope) {
        var ids = edit().changedIDs(state, config());
        return {
            store_id: (scope && scope.store_id) || "",
            currency: (scope && scope.currency) || "",
            prices: ids.map(function (vid) {
                return { variant_id: vid, amount: Number(state.edits[vid]) };
            })
        };
    }

    // config is the grid for one scope; view: {currency, minorExample}.
    function config(scope, minorExample) {
        var currency = (scope && scope.currency) || "";
        return {
            path: "/admin/prices",
            filters: [{ key: "sku", label: "SKU" }, { key: "product", label: "Product" }],
            columns: [
                { label: "SKU" }, { label: "Product" }, { label: "Variant" },
                { label: "Price in " + currency + ", smallest unit (" + (minorExample || "") + ")" },
                { label: "Scope" }
            ],
            noun: ["price", "prices"],
            rowNoun: "variants",
            emptyText: "No variants found.",
            loadError: "Failed to load bulk prices.",
            idOf: function (row) { return row.variant_id; },
            loadedOf: function (row) { return row.price && row.price.amount != null ? String(row.price.amount) : ""; },
            inputLabel: function (row) { return "Price for " + (row.sku || row.variant_id); },
            undoLabel: function (row) { return "Undo price change for " + (row.sku || row.variant_id); },
            placeholderOf: function (row, state) {
                return state.loaded[row.variant_id] === "" && hasFallback(row) ? String(row.global_fallback.amount) : "";
            },
            settle: settle,
            cellsHTML: function (row, input) {
                return ["<td>" + esc(row.sku) + "</td>", "<td>" + esc(row.product_name) + "</td>", "<td>" + esc(row.variant_name) + "</td>",
                    "<td>" + input + "</td>", "<td>" + scopeBadgeHTML(row) + "</td>"];
            },
            readPage: function (data) {
                return Array.isArray(data.rows) ? { rows: data.rows, total: data.total } : null;
            },
            saveRequest: function (state) {
                return { path: "/admin/prices/batch", method: "PUT", body: saveBody(state, scope) };
            }
        };
    }

    // mount renders the grid in opts.host and wires it. opts: {host, api,
    // scope: {store_id, currency}, canWrite, minorExample, setTimeout,
    // clearTimeout}. Returns {reload, changeCount, state}.
    function mount(opts) {
        return edit().mount({
            host: opts.host,
            api: opts.api,
            config: config(opts.scope, opts.minorExample),
            canWrite: opts.canWrite,
            setTimeout: opts.setTimeout,
            clearTimeout: opts.clearTimeout
        });
    }

    var api = {
        config: config,
        settle: settle,
        saveBody: saveBody,
        mount: mount
    };

    root.ShopandaBulkPricesGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
