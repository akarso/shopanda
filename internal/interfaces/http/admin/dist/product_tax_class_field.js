// product_tax_class_field.js — "Tax class" select on the product form
// (PR-1913e). "" = shop default (Settings → Tax default class, with the type
// rule: downloadable products use Digital). Rate hints come from the tax
// rates and the store country when admin.js could load them; without them
// the options show the class names only. Loaded after tax_rates_admin_ui.js
// and before admin.js. CommonJS-exported for Node tests.
(function (root) {
    "use strict";

    var CLASSES = ["standard", "reduced", "zero", "digital"];
    var NAMES = { standard: "Standard", reduced: "Reduced", zero: "Zero", digital: "Digital" };

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // screenLink is the sidebar link from admin_screen_link.js (PR-1906b), or
    // fallback text when that module is not loaded (Node tests).
    function screenLink(path, fallback, opts) {
        var link = root.ShopandaAdminScreenLink;
        if (link) {
            try {
                return link.html(path, opts);
            } catch (err) {
                // unknown path: plain text below
            }
        }
        return esc(fallback + (opts && opts.suffix ? opts.suffix : ""));
    }

    function taxUI() {
        if (root.ShopandaTaxRatesAdminUI) {
            return root.ShopandaTaxRatesAdminUI;
        }
        return null;
    }

    // optionLabel names a class with its rate in the store country when
    // hints are given ("Reduced — 8% in PL").
    function optionLabel(cls, hints) {
        var ui = taxUI();
        if (hints && ui && ui.classOptionLabel) {
            return ui.classOptionLabel(cls, hints.rates, hints.country, hints.storeID);
        }
        return NAMES[cls] || cls;
    }

    // pickTaxClass reads the stored class from an API product ("" = default).
    function pickTaxClass(raw) {
        if (!raw) {
            return "";
        }
        var v = raw.tax_class != null ? raw.tax_class : raw.TaxClass;
        return String(v || "").trim().toLowerCase();
    }

    // fieldHTML renders the select. current: stored class ("" = default).
    // hints: {rates, country, storeID, defaultClass} or null.
    function fieldHTML(current, hints) {
        current = String(current || "").toLowerCase();
        var defaultName = "";
        if (hints && hints.defaultClass && NAMES[hints.defaultClass]) {
            defaultName = " (" + optionLabel(hints.defaultClass, hints) + ")";
        }
        var html = '<div class="admin-field admin-form-wide"><label>Tax class<select name="tax_class">' +
            '<option value=""' + (current === "" ? " selected" : "") + ">" + esc("Shop default" + defaultName) + "</option>";
        var known = false;
        for (var i = 0; i < CLASSES.length; i++) {
            var cls = CLASSES[i];
            if (cls === current) {
                known = true;
            }
            html += '<option value="' + cls + '"' + (cls === current ? " selected" : "") + ">" + esc(optionLabel(cls, hints)) + "</option>";
        }
        if (current !== "" && !known) {
            html += '<option value="' + esc(current) + '" selected>' + esc(current) + " (unknown)</option>";
        }
        html += "</select></label>" +
            '<small class="admin-form-hint">Shop default: the default class from ' + screenLink("/admin/settings/tax", "Settings → Tax") + '; downloadable products use Digital ' +
            "and bundles follow their components. Choose a class here for goods taxed differently, such as books or food (Reduced).</small></div>";
        return html;
    }

    // appendPayload sends the select value as tax_class ("" = default).
    function appendPayload(form, payload) {
        if (!form || !form.elements || !form.elements.tax_class || !payload) {
            return;
        }
        payload.tax_class = String(form.elements.tax_class.value || "");
    }

    var api = {
        CLASSES: CLASSES,
        optionLabel: optionLabel,
        pickTaxClass: pickTaxClass,
        fieldHTML: fieldHTML,
        appendPayload: appendPayload
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaProductTaxClassField = api;
})(typeof window !== "undefined" ? window : globalThis);
