// product_form_sections.js — the product form in titled sections (PR-2156).
// formHTML lays out the fields Save Product sends: General (the core
// product fields in schema order), Attributes (the attribute group
// fieldsets), Price and tax, Shipping, Media. A section with nothing to
// show is left out. Fields keep their names and markup; only their place
// on the page changes. Loaded before admin.js. CommonJS-exported for Node
// tests.
(function (root) {
    "use strict";

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function isAttributeField(field) {
        return !!(field && field.meta && field.meta.attribute === true);
    }

    // sectionHTML wraps body in a titled section; "" when body is empty.
    function sectionHTML(id, title, body) {
        if (!body) {
            return "";
        }
        var headingID = "product-form-section-" + esc(id) + "-title";
        return '<section class="admin-form-section" id="product-form-section-' + esc(id) + '" aria-labelledby="' + headingID + '">' +
            '<h3 id="' + headingID + '">' + esc(title) + '</h3>' +
            body +
            '</section>';
    }

    // formHTML renders the product form sections. renderField(field) gives
    // one core field's markup; parts.attributes(fields) gives the attribute
    // fields' markup; parts.price, parts.shipping and parts.media are ready
    // HTML for their sections.
    function formHTML(fields, renderField, parts) {
        var core = "";
        var attrs = [];
        parts = parts || {};
        for (var i = 0; i < (fields || []).length; i++) {
            if (isAttributeField(fields[i])) {
                attrs.push(fields[i]);
            } else {
                core += renderField(fields[i]);
            }
        }
        var attrsHTML = attrs.length && parts.attributes ? parts.attributes(attrs) : "";
        return sectionHTML("general", "General", core) +
            sectionHTML("attributes", "Attributes", attrsHTML) +
            sectionHTML("price", "Price and tax", parts.price || "") +
            sectionHTML("shipping", "Shipping", parts.shipping || "") +
            sectionHTML("media", "Media", parts.media || "");
    }

    var api = {
        sectionHTML: sectionHTML,
        formHTML: formHTML
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaProductFormSections = api;
})(typeof window !== "undefined" ? window : globalThis);
