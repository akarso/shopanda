// tax_rates_admin_ui.js — Settings → Tax (Phase 12 PR-1091).
(function (root) {
    "use strict";

    function escText(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function escAttr(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/"/g, "&quot;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function pageHTML() {
        return '<h2>Tax</h2>' +
            '<p>Rates are basis points (2100 = 21%). Saving <code>standard</code> creates a missing <code>digital</code> row at the same rate and does not change a digital rate that is already stored. Saving <code>digital</code> writes only that class. A rate of 0 is allowed only for class <code>zero</code>.</p>' +
            '<div id="tax-rates-msg"></div>' +
            '<div id="tax-rates-table"></div>' +
            '<div id="tax-rates-form"></div>';
    }

    function tableHTML(rates) {
        var rows = Array.isArray(rates) ? rates : [];
        if (rows.length === 0) {
            return "<p>No tax rates stored yet.</p>";
        }
        var html = "<table><thead><tr><th>Country</th><th>Class</th><th>Store</th><th>Rate (bps)</th></tr></thead><tbody>";
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            var store = row.store_id ? row.store_id : "(global)";
            html += "<tr><td>" + escText(row.country) + "</td><td>" + escText(row.class) +
                "</td><td>" + escText(store) + "</td><td>" + escText(row.rate) + "</td></tr>";
        }
        return html + "</tbody></table>";
    }

    function formHTML(canWrite) {
        if (!canWrite) {
            return '<p class="theme-card-meta">Read only — settings.write required</p>';
        }
        return '<form id="tax-rates-save">' +
            '<label>Country <input name="country" maxlength="2" required></label> ' +
            '<label>Class <select name="class">' +
            '<option value="standard">standard</option>' +
            '<option value="reduced">reduced</option>' +
            '<option value="digital">digital</option>' +
            '<option value="zero">zero</option>' +
            '</select></label> ' +
            '<label>Store id <input name="store_id" placeholder="empty = global"></label> ' +
            '<label>Rate (bps) <input name="rate" inputmode="numeric" required></label> ' +
            '<button type="submit">Save rate</button>' +
            '</form>';
    }

    function buildSaveBody(form) {
        var rate = Number(String(form.rate || "").trim());
        if (!Number.isInteger(rate)) {
            return { error: "Rate must be a whole number of basis points." };
        }
        return {
            body: {
                country: String(form.country || "").trim(),
                class: String(form.class || "").trim(),
                store_id: String(form.store_id || "").trim(),
                rate: rate
            }
        };
    }

    var api = {
        escText: escText,
        escAttr: escAttr,
        pageHTML: pageHTML,
        tableHTML: tableHTML,
        formHTML: formHTML,
        buildSaveBody: buildSaveBody
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaTaxRatesAdminUI = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
