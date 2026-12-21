// inventory_grid.js: the Inventory screen as a paged grid with one Save
// (PR-1972c). GET /admin/inventory serves the page with SKU, product and
// status filters and a sort on every column. On hand is the one editable
// number; Save changes sends the changed rows with the on hand the page
// loaded (PUT /admin/inventory/batch), all or nothing. When on hand changed
// since the page loaded (an order or another admin), the server names the
// row and its current on hand: the row takes that as its loaded value and
// keeps the merchant's number, so a second Save is a deliberate overwrite.
// The editing comes from ShopandaAdminEditGrid. Loaded before admin.js.
(function (root) {
    "use strict";

    var STATUS_OPTIONS = [["", "All"], ["in_stock", "In stock"], ["low", "Low stock"], ["out", "Out of stock"], ["backorder", "Backorder"], ["untracked", "Not tracked"]];

    function edit() {
        return root.ShopandaAdminEditGrid;
    }

    function esc(value) {
        return edit().esc(value);
    }

    // quantityHTML marks a negative number (units owed on backorder).
    function quantityHTML(n) {
        var ui = root.ShopandaStockRulesAdminUI;
        return ui ? ui.quantityCellHTML(n) : esc(String(Number(n) || 0));
    }

    // statusHTML is the status cell; an untracked row (PR-1982b) links to
    // the product, where tracking is switched.
    function statusHTML(status, productID) {
        if (status === "untracked") {
            var label = '<span class="badge" title="Stock is not counted for this product. The on hand number is kept for when tracking is turned back on.">not tracked</span>';
            return productID ? '<a href="/admin/products/' + encodeURIComponent(productID) + '" data-link>' + label + "</a>" : label;
        }
        var badges = {
            in_stock: ["in-stock", "in stock"],
            low: ["low-stock", "low stock"],
            out: ["out-of-stock", "out of stock"]
        };
        if (status === "backorder") {
            return '<span class="badge badge-danger">backorder</span>';
        }
        var b = badges[status];
        var st = root.ShopandaAdminStatus;
        if (!b) {
            return esc(status);
        }
        return st ? st.statusBadge(b[0], b[1]) : esc(b[1]);
    }

    // saveBody sends each changed row with the on hand the page loaded.
    function saveBody(state, ids) {
        return {
            items: ids.map(function (vid) {
                return { variant_id: vid, on_hand: Number(state.edits[vid]), expected_on_hand: Number(state.loaded[vid]) };
            })
        };
    }

    // applyConflict marks the refused rows; a row whose on hand changed
    // since the page loaded takes the current on hand as its loaded value
    // and keeps the edit (unless the edit is that number).
    function applyConflict(state, body) {
        var n = edit().applyRefusal(state, body);
        var rows = body && body.error && body.error.details && body.error.details.rows;
        for (var i = 0; n && i < rows.length; i++) {
            var r = rows[i];
            if (!r || !r.variant_id || typeof r.current_on_hand !== "number" || !Object.prototype.hasOwnProperty.call(state.loaded, r.variant_id)) {
                continue;
            }
            state.loaded[r.variant_id] = String(r.current_on_hand);
            if (state.edits[r.variant_id] === state.loaded[r.variant_id]) {
                delete state.edits[r.variant_id];
            }
        }
        return n;
    }

    // config is the grid; onThreshold(n) hears the low stock threshold of
    // each page.
    function config(onThreshold) {
        return {
            path: "/admin/inventory",
            filters: [{ key: "sku", label: "SKU" }, { key: "product", label: "Product" }],
            selects: [{ key: "status", label: "Status", options: STATUS_OPTIONS }],
            defaultSort: "sku",
            columns: [
                { label: "SKU", sort: "sku" }, { label: "Product", sort: "product" }, { label: "Variant", sort: "variant" },
                { label: "On hand", sort: "on_hand" }, { label: "Reserved", sort: "reserved" },
                { label: "Available", sort: "available" }, { label: "Status", sort: "status" }
            ],
            noun: ["stock quantity", "stock quantities"],
            rowNoun: "variants",
            emptyText: "No variants found.",
            loadError: "Failed to load inventory.",
            idOf: function (row) { return row.variant_id; },
            loadedOf: function (row) { return String(Number(row.quantity) || 0); },
            inputLabel: function (row) { return "On hand for " + (row.sku || row.variant_id); },
            undoLabel: function (row) { return "Undo stock change for " + (row.sku || row.variant_id); },
            cellsHTML: function (row, input) {
                return ["<td>" + esc(row.sku) + "</td>", "<td>" + esc(row.product_name) + "</td>", "<td>" + esc(row.variant_name) + "</td>",
                    '<td class="num">' + input + "</td>",
                    '<td class="num">' + esc(String(Number(row.reserved) || 0)) + "</td>",
                    '<td class="num">' + quantityHTML(row.available) + "</td>",
                    "<td>" + statusHTML(row.status, row.product_id) + "</td>"];
            },
            readPage: function (data) {
                if (!Array.isArray(data.items)) {
                    return null;
                }
                if (onThreshold && typeof data.low_stock_threshold === "number") {
                    onThreshold(data.low_stock_threshold);
                }
                return { rows: data.items, total: data.total };
            },
            saveRequest: function (state, ids) {
                return { path: "/admin/inventory/batch", method: "PUT", body: saveBody(state, ids) };
            },
            onRefusal: applyConflict
        };
    }

    // mount renders the grid in opts.host. opts: {host, api, canWrite,
    // onThreshold, setTimeout, clearTimeout}. Returns {reload, changeCount,
    // state}.
    function mount(opts) {
        return edit().mount({
            host: opts.host,
            api: opts.api,
            config: config(opts.onThreshold),
            canWrite: opts.canWrite,
            setTimeout: opts.setTimeout,
            clearTimeout: opts.clearTimeout
        });
    }

    var api = {
        STATUS_OPTIONS: STATUS_OPTIONS,
        config: config,
        saveBody: saveBody,
        applyConflict: applyConflict,
        statusHTML: statusHTML,
        mount: mount
    };

    root.ShopandaInventoryGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
