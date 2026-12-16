// wording_admin_ui.js — Storefront wording screen helpers (PR-2239b).
// Filtering, paging, request bodies and row markup for merchant overrides
// of language pack texts. No DOM required for tests.
(function (root) {
    "use strict";

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/"/g, "&quot;")
            .replace(/'/g, "&#39;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function formsText(forms) {
        var parts = [];
        var order = ["zero", "one", "two", "few", "many", "other"];
        for (var i = 0; i < order.length; i++) {
            if (forms && Object.prototype.hasOwnProperty.call(forms, order[i])) {
                parts.push(order[i] + ": " + forms[order[i]]);
            }
        }
        return parts.join(" · ");
    }

    function valueText(v) {
        if (!v) {
            return "";
        }
        return v.forms ? formsText(v.forms) : String(v.text || "");
    }

    // packText is the text without the override; English when no pack has
    // the msgid in this language.
    function packText(m) {
        var text = valueText(m.pack);
        return m.translated ? text : text + " (English)";
    }

    // filterMessages keeps messages whose msgid, pack or override text
    // contains query (case ignored). show: all | overridden | untranslated.
    function filterMessages(messages, query, show) {
        var q = String(query || "").trim().toLowerCase();
        var out = [];
        for (var i = 0; i < (messages || []).length; i++) {
            var m = messages[i];
            if (show === "overridden" && !m.override) {
                continue;
            }
            if (show === "untranslated" && m.translated) {
                continue;
            }
            if (q !== "") {
                var hay = (m.msgid + "\n" + valueText(m.pack) + "\n" + valueText(m.override)).toLowerCase();
                if (hay.indexOf(q) === -1) {
                    continue;
                }
            }
            out.push(m);
        }
        return out;
    }

    // pageSlice is page (1-based, clamped) of list in pages of size.
    function pageSlice(list, page, size) {
        var pages = Math.max(1, Math.ceil(list.length / size));
        var p = Math.min(Math.max(1, page | 0), pages);
        return { items: list.slice((p - 1) * size, p * size), page: p, pages: pages };
    }

    // putBody is the PUT /admin/wording/{language} body from the row's
    // field values ({text} or one value per form), or an error to show.
    function putBody(m, values, pluralForms) {
        values = values || {};
        if (!m.plural) {
            var text = String(values.text || "").trim();
            if (text === "") {
                return { ok: false, error: "Enter a text, or use Reset to go back to the pack text." };
            }
            return { ok: true, body: { msgid: m.msgid, text: text } };
        }
        var forms = {};
        var empty = [];
        for (var i = 0; i < pluralForms.length; i++) {
            var f = pluralForms[i];
            var v = String(values[f] || "").trim();
            if (v === "") {
                empty.push(f);
            }
            forms[f] = v;
        }
        if (empty.length > 0) {
            return { ok: false, error: "Fill in every form: " + empty.join(", ") + "." };
        }
        return { ok: true, body: { msgid: m.msgid, forms: forms } };
    }

    function inputHTML(index, form, label, value) {
        return '<label class="wording-field">' +
            (label ? '<span class="wording-form">' + esc(label) + "</span>" : "") +
            '<input type="text" data-index="' + index + '" data-form="' + esc(form) + '"' +
            ' value="' + esc(value) + '" aria-label="' + esc(label ? "Override, " + label : "Override") + '">' +
            "</label>";
    }

    // rowHTML is one table row. index points into the page's messages;
    // canWrite shows fields and buttons, else the override as text.
    function rowHTML(m, index, pluralForms, canWrite) {
        var cells = "<td><code>" + esc(m.msgid) + "</code></td>" +
            '<td class="wording-pack">' + esc(packText(m)) + "</td>";
        if (!canWrite) {
            return "<tr>" + cells + "<td>" + (m.override ? esc(valueText(m.override)) : "—") + "</td></tr>";
        }
        var fields = "";
        if (m.plural) {
            var forms = (m.override && m.override.forms) || {};
            for (var i = 0; i < pluralForms.length; i++) {
                fields += inputHTML(index, pluralForms[i], pluralForms[i], forms[pluralForms[i]] || "");
            }
        } else {
            fields = inputHTML(index, "text", "", (m.override && m.override.text) || "");
        }
        var buttons = '<button type="button" class="secondary" data-action="save" data-index="' + index + '">Save</button>';
        if (m.override) {
            buttons += ' <button type="button" class="admin-button-danger" data-action="reset" data-index="' + index + '">Reset</button>';
        }
        return "<tr>" + cells +
            "<td>" + fields + '<div class="wording-actions">' + buttons +
            ' <span class="wording-status" role="status" data-status="' + index + '"></span></div></td></tr>';
    }

    var api = {
        esc: esc,
        packText: packText,
        filterMessages: filterMessages,
        pageSlice: pageSlice,
        putBody: putBody,
        rowHTML: rowHTML
    };

    root.ShopandaWordingAdminUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
}(typeof globalThis !== "undefined" ? globalThis : this));
