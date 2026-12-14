// product_attribute_groups.js — product form attribute sections (PR-1993).
// The product.form schema lists attribute fields in group order, each with
// meta.attribute_group / attribute_group_label / attribute_group_hidden.
// fieldsHTML wraps each run of same-group fields in a fieldset; a hidden
// group is folded into a closed <details> (its inputs still submit, so values
// are kept). Ungrouped attribute fields go under "Other attributes".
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

    function isAttributeField(field) {
        return !!(field && field.meta && field.meta.attribute === true);
    }

    // needsEmptyOption: an optional attribute select must offer "no value",
    // or saving the form would silently store its first option.
    function needsEmptyOption(field) {
        return isAttributeField(field) && field.type === "select" && !field.required;
    }

    function groupKey(field) {
        if (!isAttributeField(field)) {
            return null;
        }
        return field.meta.attribute_group ? "g:" + field.meta.attribute_group : "other";
    }

    function openSection(field) {
        var meta = field.meta;
        var code = meta.attribute_group || "";
        var label = code ? (meta.attribute_group_label || code) : "Other attributes";
        if (code && meta.attribute_group_hidden === true) {
            return {
                open: '<details class="product-attribute-group" data-attribute-group="' + esc(code) + '">' +
                    '<summary>' + esc(label) + ' (hidden group)</summary>',
                close: '</details>'
            };
        }
        return {
            open: '<fieldset class="product-attribute-group" data-attribute-group="' + esc(code || "other") + '">' +
                '<legend>' + esc(label) + '</legend>',
            close: '</fieldset>'
        };
    }

    // fieldsHTML renders every field with renderField(field) and wraps the
    // attribute fields in group sections. Core fields are left as they are.
    // Optional extra = {afterGroup: code, html: string} inserts html right
    // after that group's section; when the group is absent, before the first
    // attribute section (or at the end) — PR-1992 weight next to Basic.
    function fieldsHTML(fields, renderField, extra) {
        var html = "";
        var current = null;
        var section = null;
        var extraDone = !(extra && extra.html);
        var groups = {};
        var i;
        for (i = 0; i < (fields || []).length; i++) {
            var k = groupKey(fields[i]);
            if (k !== null) {
                groups[k] = true;
            }
        }
        var anchor = extraDone ? null : "g:" + (extra.afterGroup || "");
        if (anchor !== null && !groups[anchor]) {
            anchor = "";
        }
        for (i = 0; i < (fields || []).length; i++) {
            var f = fields[i];
            var key = groupKey(f);
            if (key !== current) {
                if (section) {
                    html += section.close;
                    section = null;
                }
                if (!extraDone && current === anchor && anchor !== "") {
                    html += extra.html;
                    extraDone = true;
                }
                if (!extraDone && anchor === "" && key !== null) {
                    html += extra.html;
                    extraDone = true;
                }
                if (key !== null) {
                    section = openSection(f);
                    html += section.open;
                }
                current = key;
            }
            html += renderField(f);
        }
        if (section) {
            html += section.close;
        }
        if (!extraDone) {
            html += extra.html;
        }
        return html;
    }

    // keepOrder returns the checked codes in the group's previous order, with
    // newly checked codes appended in the order given.
    function keepOrder(previous, checked) {
        var want = {};
        var i;
        for (i = 0; i < (checked || []).length; i++) {
            want[checked[i]] = true;
        }
        var out = [];
        var seen = {};
        for (i = 0; i < (previous || []).length; i++) {
            var code = previous[i];
            if (want[code] && !seen[code]) {
                out.push(code);
                seen[code] = true;
            }
        }
        for (i = 0; i < (checked || []).length; i++) {
            if (!seen[checked[i]]) {
                out.push(checked[i]);
                seen[checked[i]] = true;
            }
        }
        return out;
    }

    var api = {
        keepOrder: keepOrder,
        isAttributeField: isAttributeField,
        needsEmptyOption: needsEmptyOption,
        fieldsHTML: fieldsHTML
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaProductAttributeGroups = api;
})(typeof window !== "undefined" ? window : globalThis);
