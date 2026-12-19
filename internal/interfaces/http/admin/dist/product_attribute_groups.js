// product_attribute_groups.js — product form attribute sections (PR-1993).
// The product.form schema lists attribute fields in group order, each with
// meta.attribute_group / attribute_group_label / attribute_group_hidden.
// fieldsHTML wraps each run of same-group fields in a fieldset; a hidden
// group is folded into a closed <details> (its inputs still submit, so values
// are kept). Ungrouped attribute fields go under "Other attributes".
// PR-2157: a group a product chooses (meta.attribute_group_per_product) is
// marked data-attribute-group-per-product; the Attribute group select shows
// the chosen one and hides the others (their values are still sent).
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

    function isPerProductGroupField(field) {
        return isAttributeField(field) && !!field.meta.attribute_group && field.meta.attribute_group_per_product === true;
    }

    function openSection(field) {
        var meta = field.meta;
        var code = meta.attribute_group || "";
        var label = code ? (meta.attribute_group_label || code) : "Other attributes";
        var perProduct = isPerProductGroupField(field) ? ' data-attribute-group-per-product="true"' : "";
        if (code && meta.attribute_group_hidden === true) {
            return {
                open: '<details class="product-attribute-group" data-attribute-group="' + esc(code) + '"' + perProduct + '>' +
                    '<summary>' + esc(label) + ' (hidden group)</summary>',
                close: '</details>'
            };
        }
        return {
            open: '<fieldset class="product-attribute-group" data-attribute-group="' + esc(code || "other") + '"' + perProduct + '>' +
                '<legend>' + esc(label) + '</legend>',
            close: '</fieldset>'
        };
    }

    // fieldsHTML renders every field with renderField(field) and wraps the
    // attribute fields in group sections. Core fields are left as they are.
    function fieldsHTML(fields, renderField) {
        var html = "";
        var current = null;
        var section = null;
        for (var i = 0; i < (fields || []).length; i++) {
            var f = fields[i];
            var key = groupKey(f);
            if (key !== current) {
                if (section) {
                    html += section.close;
                    section = null;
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
        return html;
    }

    // perProductGroups lists the groups a product chooses, in field order:
    // [{code, label}].
    function perProductGroups(fields) {
        var out = [];
        var seen = {};
        for (var i = 0; i < (fields || []).length; i++) {
            var f = fields[i];
            if (!isPerProductGroupField(f) || seen[f.meta.attribute_group]) {
                continue;
            }
            seen[f.meta.attribute_group] = true;
            out.push({ code: f.meta.attribute_group, label: f.meta.attribute_group_label || f.meta.attribute_group });
        }
        return out;
    }

    // selectHTML renders the Attribute group select (PR-2157), or "" when
    // there is no group to choose and none chosen. A chosen code that is
    // not in groups (deleted, or put on every product since) stays
    // selected, marked, so saving keeps it until another choice is made.
    function selectHTML(groups, current) {
        current = String(current || "");
        if (!(groups || []).length && current === "") {
            return "";
        }
        var html = '<div class="admin-field admin-form-wide"><label>Attribute group' +
            '<select name="attribute_group" data-attribute-group-select>' +
            '<option value=""' + (current === "" ? " selected" : "") + '>None: show every group</option>';
        var known = current === "";
        for (var i = 0; i < (groups || []).length; i++) {
            var g = groups[i];
            if (g.code === current) {
                known = true;
            }
            html += '<option value="' + esc(g.code) + '"' + (g.code === current ? " selected" : "") + '>' + esc(g.label) + '</option>';
        }
        if (!known) {
            html += '<option value="' + esc(current) + '" selected>' + esc(current) + ' (no longer a group to choose)</option>';
        }
        return html + '</select></label>' +
            '<small class="admin-form-hint">Choose the group this product belongs to: only its attributes show here. Values of the other groups are kept and come back when you choose that group again. The groups under Attributes are on every product.</small></div>';
    }

    // shownGroup is the group whose section shows next to the groups on
    // every product: chosen when it is one of the sections, else "" (every
    // group shows).
    function shownGroup(sections, chosen) {
        for (var i = 0; i < sections.length; i++) {
            if (chosen !== "" && sections[i].getAttribute("data-attribute-group") === chosen) {
                return chosen;
            }
        }
        return "";
    }

    // applyChoice shows the chosen group's section and hides the other
    // groups a product chooses. A hidden section's controls are disabled
    // (no browser check on a field nobody sees) but keep their values,
    // which the product form still sends. Controls disabled for another
    // reason are left as they are.
    function applyChoice(root, chosen) {
        var sections = Array.prototype.slice.call(root.querySelectorAll("[data-attribute-group-per-product]"));
        var shown = shownGroup(sections, String(chosen || ""));
        for (var i = 0; i < sections.length; i++) {
            var hide = shown !== "" && sections[i].getAttribute("data-attribute-group") !== shown;
            sections[i].hidden = hide;
            var controls = sections[i].querySelectorAll("input, select, textarea");
            for (var c = 0; c < controls.length; c++) {
                var el = controls[c];
                if (hide && !el.disabled) {
                    el.disabled = true;
                    el.setAttribute("data-attribute-group-off", "");
                } else if (!hide && el.hasAttribute("data-attribute-group-off")) {
                    el.disabled = false;
                    el.removeAttribute("data-attribute-group-off");
                }
            }
        }
        return shown;
    }

    // bindSelect applies the select's choice now and on every change.
    function bindSelect(form) {
        var select = form && form.querySelector("[data-attribute-group-select]");
        if (!select) {
            return;
        }
        applyChoice(form, select.value);
        select.addEventListener("change", function () {
            applyChoice(form, select.value);
        });
    }

    // appendPayload sends the select's value as attribute_group ("" =
    // none); without the select the product's group is left unchanged.
    function appendPayload(form, payload) {
        var select = form && form.elements && form.elements.attribute_group;
        if (select && payload) {
            payload.attribute_group = String(select.value || "");
        }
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
        fieldsHTML: fieldsHTML,
        perProductGroups: perProductGroups,
        selectHTML: selectHTML,
        applyChoice: applyChoice,
        bindSelect: bindSelect,
        appendPayload: appendPayload
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaProductAttributeGroups = api;
})(typeof window !== "undefined" ? window : globalThis);
