// product_weight_field.js — "This item has weight" + weight in kg on the
// product form and variant rows (PR-1992). The server stores whole grams and
// parses the kg text ("1,25" or "1.25"); the form only formats and sends it.
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    "use strict";

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // formatKg shows grams as kilograms with a dot, without trailing zeros.
    function formatKg(grams) {
        if (grams == null || grams === "" || isNaN(Number(grams))) {
            return "";
        }
        var g = Math.round(Number(grams));
        var whole = Math.floor(g / 1000);
        var frac = String(g % 1000);
        while (frac.length < 3) {
            frac = "0" + frac;
        }
        frac = frac.replace(/0+$/, "");
        return frac ? whole + "." + frac : String(whole);
    }

    // formatKgNumber shows a kg number from the API (rate tiers) the same way.
    function formatKgNumber(kg) {
        if (kg == null || kg === "" || isNaN(Number(kg))) {
            return "";
        }
        return formatKg(Math.round(Number(kg) * 1000));
    }

    function pickWeight(raw) {
        if (!raw) {
            return { hasWeight: true, grams: null };
        }
        var has = raw.has_weight != null ? raw.has_weight : raw.HasWeight;
        var grams = raw.weight_grams != null ? raw.weight_grams : raw.WeightGrams;
        return { hasWeight: has == null ? true : !!has, grams: grams == null ? null : Number(grams) };
    }

    function missing(hasWeight, kgText) {
        return !!hasWeight && String(kgText || "").trim() === "";
    }

    var MISSING_TEXT = "Weight missing: shipping cannot price this product by weight until you enter a weight here or on every variant.";

    // sectionHTML renders the weight fieldset for the product form. A new
    // product (no raw product) starts with the box ticked; the server still
    // turns it off for virtual and downloadable types when it is not sent.
    function sectionHTML(rawProduct) {
        var w = pickWeight(rawProduct);
        var kg = formatKg(w.grams);
        return '<fieldset class="product-attribute-group product-weight-field" data-product-weight>' +
            '<legend>Weight</legend>' +
            '<label><input type="checkbox" name="has_weight"' + (w.hasWeight ? ' checked' : '') + (rawProduct ? '' : ' data-weight-untouched') + '> This item has weight</label>' +
            '<label>Weight (kg)<input type="text" name="weight" inputmode="decimal" autocomplete="off" placeholder="e.g. 1,25" value="' + esc(kg) + '"></label>' +
            '<p class="settings-scope-note">Use a comma or a dot. Off for downloads, services and other items without weight: weight-based shipping skips them. Virtual and downloadable products are always skipped.</p>' +
            '<p class="product-weight-missing" role="status" data-weight-missing' + (missing(w.hasWeight, kg) ? '' : ' hidden') + '>' + esc(MISSING_TEXT) + '</p>' +
            '</fieldset>';
    }

    // appendPayload adds has_weight and weight (kg text; "" clears) when the
    // weight fields are on the form.
    function appendPayload(form, payload) {
        if (!form || !form.elements || !form.elements.has_weight || !form.elements.weight) {
            return payload;
        }
        var box = form.elements.has_weight;
        // A new product leaves the default to the server (off for virtual and
        // downloadable) until the box is changed by hand.
        if (!(box.hasAttribute && box.hasAttribute("data-weight-untouched"))) {
            payload.has_weight = !!box.checked;
        }
        payload.weight = String(form.elements.weight.value || "").trim();
        return payload;
    }

    // bind keeps the "Weight missing" note in step with the inputs.
    function bind(form) {
        if (!form || !form.elements || !form.elements.has_weight || !form.elements.weight) {
            return;
        }
        var note = form.querySelector("[data-weight-missing]");
        var sync = function () {
            if (note) {
                note.hidden = !missing(form.elements.has_weight.checked, form.elements.weight.value);
            }
        };
        form.elements.has_weight.addEventListener("change", function () {
            form.elements.has_weight.removeAttribute("data-weight-untouched");
            sync();
        });
        form.elements.weight.addEventListener("input", sync);
    }

    // variantCellHTML is the weight input on a variant row (blank = use the
    // product weight).
    function variantCellHTML(grams) {
        return '<input data-field="weight" type="text" inputmode="decimal" autocomplete="off" placeholder="product weight" aria-label="Weight in kg" value="' + esc(formatKg(grams)) + '">';
    }

    var api = {
        formatKg: formatKg,
        formatKgNumber: formatKgNumber,
        pickWeight: pickWeight,
        missing: missing,
        sectionHTML: sectionHTML,
        appendPayload: appendPayload,
        bind: bind,
        variantCellHTML: variantCellHTML
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaProductWeightField = api;
})(typeof window !== "undefined" ? window : globalThis);
