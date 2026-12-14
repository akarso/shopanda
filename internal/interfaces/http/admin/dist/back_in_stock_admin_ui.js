// back_in_stock_admin_ui.js — Customers → Back-in-stock sign-ups: list with
// filters, paging and CSV export (Phase 21 PR-2114). Pure render helpers;
// admin.js does the requests. Loaded before admin.js.
(function (root) {
    "use strict";

    var STATUSES = ["pending", "confirmed", "notified", "unsubscribed"];

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function filterQuery(filters) {
        var f = filters || {};
        var parts = [];
        if (f.status) {
            parts.push("status=" + encodeURIComponent(f.status));
        }
        var email = String(f.email || "").trim().toLowerCase();
        if (email) {
            parts.push("email=" + encodeURIComponent(email));
        }
        return parts.join("&");
    }

    // listURL asks for limit+1 rows: the extra row only tells whether a next
    // page exists.
    function listURL(filters, offset, limit) {
        var q = filterQuery(filters);
        return "/admin/back-in-stock?offset=" + offset + "&limit=" + (limit + 1) + (q ? "&" + q : "");
    }

    function exportURL(filters) {
        var q = filterQuery(filters);
        return "/admin/back-in-stock/export" + (q ? "?" + q : "");
    }

    function filtersHTML(filters) {
        var f = filters || {};
        var opts = '<option value="">All statuses</option>';
        STATUSES.forEach(function (s) {
            opts += '<option value="' + s + '"' + (f.status === s ? " selected" : "") + ">" + s + "</option>";
        });
        return '<form class="bis-filters" data-bis-filters>' +
            '<label>Status <select name="status">' + opts + "</select></label> " +
            '<label>Email address <input type="email" name="email" autocomplete="off" placeholder="whole address" value="' + esc(f.email || "") + '"></label> ' +
            '<button type="submit">Apply</button> ' +
            '<button type="button" data-bis-export>Export CSV</button>' +
            "</form>";
    }

    function lastStep(row, fmt) {
        var at = { confirmed: row.confirmed_at, notified: row.notified_at, unsubscribed: row.unsubscribed_at }[row.status];
        return esc(row.status) + (at ? " " + esc(fmt(at)) : "");
    }

    function rowsHTML(rows, fmt) {
        fmt = fmt || String;
        var html = '<table class="admin-table admin-table-list"><thead><tr>' +
            "<th scope=\"col\">Signed up</th><th scope=\"col\">Email</th><th scope=\"col\">Product</th><th scope=\"col\">Status</th>" +
            "</tr></thead><tbody>";
        if (!rows || rows.length === 0) {
            return html + '<tr><td colspan="4" class="empty-state">No sign-ups match.</td></tr></tbody></table>';
        }
        rows.forEach(function (r) {
            var account = r.customer_id
                ? ' <a href="/admin/customers/' + encodeURIComponent(r.customer_id) + '" data-link>account</a>'
                : "";
            html += "<tr><td>" + esc(fmt(r.created_at)) + "</td>" +
                "<td>" + esc(r.email) + account + "</td>" +
                '<td><a href="/admin/products/' + encodeURIComponent(r.product_id || "") + '" data-link>' + esc(r.product_name || r.product_id) + "</a>" +
                (r.product_slug ? " <code>" + esc(r.product_slug) + "</code>" : "") + "</td>" +
                "<td>" + lastStep(r, fmt) + "</td></tr>";
        });
        return html + "</tbody></table>";
    }

    function pageSlice(rows, limit) {
        var list = Array.isArray(rows) ? rows : [];
        return { rows: list.slice(0, limit), hasNext: list.length > limit };
    }

    function pagerHTML(offset, limit, count, hasNext) {
        var range = count > 0 ? "Sign-ups " + (offset + 1) + "–" + (offset + count) : "No sign-ups";
        return '<nav class="products-pager" aria-label="Sign-up pages">' +
            '<button type="button" data-bis-page="prev"' + (offset > 0 ? "" : " disabled") + ">Previous</button> " +
            '<span aria-live="polite">' + range + "</span> " +
            '<button type="button" data-bis-page="next"' + (hasNext ? "" : " disabled") + ">Next</button>" +
            "</nav>";
    }

    var api = {
        listURL: listURL,
        exportURL: exportURL,
        filtersHTML: filtersHTML,
        rowsHTML: rowsHTML,
        pageSlice: pageSlice,
        pagerHTML: pagerHTML
    };

    root.ShopandaBackInStockAdminUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
