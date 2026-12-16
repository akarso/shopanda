// batch_change_form.js — the "Change" rows of a batch edit form, shared by
// the product attribute batch (PR-1985) and the customer batch (PR-1997b).
// Each field is one row: a "Change" checkbox and a value control that stays
// disabled until Change is ticked; unticked fields are not sent. A screen
// passes its field definitions:
//   {code, label, type: "text" | "number" | "boolean" | "select", required,
//    options: ["v", …] or [{value, label}, …] (select),
//    trueLabel / falseLabel (boolean, default Yes / No)}.
// Loaded before admin.js; also CommonJS-exported for Node tests.
(function (root) {
    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function cssEscape(s) {
        return String(s).replace(/["\\]/g, "\\$&");
    }

    function optionOf(o) {
        return o !== null && typeof o === "object" ? { value: String(o.value), label: String(o.label == null ? o.value : o.label) } : { value: String(o), label: String(o) };
    }

    function valueControlHTML(field, label) {
        var name = 'data-batch-value="' + esc(field.code) + '" aria-label="' + label + ' value"';
        if (field.type === "number") {
            return '<input type="number" step="any" ' + name + ' disabled>';
        }
        if (field.type === "boolean") {
            return '<select ' + name + ' disabled><option value="true">' + esc(field.trueLabel || "Yes") + '</option>' +
                '<option value="false">' + esc(field.falseLabel || "No") + '</option></select>';
        }
        if (field.type === "select") {
            var html = '<select ' + name + ' disabled>';
            if (!field.required) {
                html += '<option value="">(empty)</option>';
            }
            var opts = field.options || [];
            for (var i = 0; i < opts.length; i++) {
                var o = optionOf(opts[i]);
                html += '<option value="' + esc(o.value) + '">' + esc(o.label) + '</option>';
            }
            return html + '</select>';
        }
        return '<input type="text" ' + name + ' disabled>';
    }

    // rowsHTML renders one table row per field.
    function rowsHTML(fields) {
        var html = "";
        fields = fields || [];
        for (var i = 0; i < fields.length; i++) {
            var f = fields[i];
            var label = esc(f.label || f.code);
            html += '<tr>' +
                '<td><label><input type="checkbox" data-batch-change="' + esc(f.code) + '" aria-label="Change ' + label + '"> Change</label></td>' +
                '<td>' + label + (f.required ? ' (required)' : '') + '</td>' +
                '<td>' + valueControlHTML(f, label) + '</td>' +
                '</tr>';
        }
        return html;
    }

    // collect turns form entries ({code: {change, value}}) into {code: value}
    // for the ticked fields. Empty number or empty select means "no value"
    // (null). Returns {ok, values, count} or {ok: false, error}.
    function collect(fields, entries) {
        var out = {};
        var count = 0;
        fields = fields || [];
        entries = entries || {};
        for (var i = 0; i < fields.length; i++) {
            var f = fields[i];
            var e = entries[f.code];
            if (!e || !e.change) {
                continue;
            }
            var raw = e.value == null ? "" : String(e.value);
            var v;
            if (f.type === "number") {
                if (raw.trim() === "") {
                    v = null;
                } else {
                    v = Number(raw);
                    if (!isFinite(v)) {
                        return { ok: false, error: (f.label || f.code) + " must be a number." };
                    }
                }
            } else if (f.type === "boolean") {
                v = raw === "true";
            } else if (f.type === "select") {
                v = raw === "" ? null : raw;
            } else {
                v = raw;
            }
            out[f.code] = v;
            count++;
        }
        return { ok: true, values: out, count: count };
    }

    // readEntries reads each field's Change box and value from the form.
    function readEntries(form, fields) {
        var entries = {};
        fields = fields || [];
        for (var i = 0; i < fields.length; i++) {
            var code = fields[i].code;
            var change = form.querySelector('[data-batch-change="' + cssEscape(code) + '"]');
            var value = form.querySelector('[data-batch-value="' + cssEscape(code) + '"]');
            entries[code] = {
                change: !!(change && change.checked),
                value: value ? value.value : ""
            };
        }
        return entries;
    }

    // bindToggles enables each value control while its Change box is ticked.
    function bindToggles(form) {
        Array.prototype.forEach.call(form.querySelectorAll("[data-batch-change]"), function (box) {
            box.addEventListener("change", function () {
                var value = form.querySelector('[data-batch-value="' + cssEscape(box.getAttribute("data-batch-change")) + '"]');
                if (value) {
                    value.disabled = !box.checked;
                }
            });
        });
    }

    var api = {
        esc: esc,
        rowsHTML: rowsHTML,
        collect: collect,
        readEntries: readEntries,
        bindToggles: bindToggles
    };

    root.ShopandaBatchChangeForm = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
