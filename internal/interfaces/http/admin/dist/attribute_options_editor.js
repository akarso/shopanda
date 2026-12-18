// Attribute option rows editor (PR-1948b): a select attribute's options as
// rows of value, default label and one label per store language, with
// up / down arrows, a small × to remove a row and a small + to add one.
// Pure helpers build and change the rows; mount() renders them into a
// container and handles its events (no inline handlers, CSP). The language
// columns come from GET /api/v1/admin/attribute-languages. A label for a
// language no store offers any more has no column but is kept and sent back,
// and the server keeps it (PR-1948b). PR-1957 reuses this for enum fields.
(function (root) {
    "use strict";

    function esc(s) {
        return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
            return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
        });
    }

    function own(obj, key) {
        return Object.prototype.hasOwnProperty.call(obj, key);
    }

    // rowsFromOptions turns API options ({value, label, labels} or, before
    // PR-1948, plain strings) into editable rows.
    function rowsFromOptions(options) {
        var rows = [];
        (Array.isArray(options) ? options : []).forEach(function (o) {
            if (o !== null && typeof o === "object") {
                var labels = {};
                var src = o.labels && typeof o.labels === "object" ? o.labels : {};
                Object.keys(src).forEach(function (k) {
                    labels[k] = String(src[k] == null ? "" : src[k]);
                });
                rows.push({ value: String(o.value == null ? "" : o.value), label: String(o.label == null ? "" : o.label), labels: labels });
                return;
            }
            rows.push({ value: String(o), label: "", labels: {} });
        });
        return rows;
    }

    function emptyRow() {
        return { value: "", label: "", labels: {} };
    }

    function rowIsBlank(row) {
        if (row.value.trim() !== "" || row.label.trim() !== "") {
            return false;
        }
        return Object.keys(row.labels).every(function (k) {
            return String(row.labels[k]).trim() === "";
        });
    }

    // moveRow returns a copy of rows with row i moved by delta (-1 up, +1
    // down); out of range leaves the order.
    function moveRow(rows, i, delta) {
        var out = rows.slice();
        var j = i + delta;
        if (i < 0 || i >= out.length || j < 0 || j >= out.length) {
            return out;
        }
        var row = out[i];
        out[i] = out[j];
        out[j] = row;
        return out;
    }

    function removeRow(rows, i) {
        return rows.filter(function (_, k) {
            return k !== i;
        });
    }

    // rowErrors maps a row index to its problem: a label without a value, or
    // a value already used by an earlier row. Blank rows are ignored.
    function rowErrors(rows) {
        var errors = {};
        var seen = {};
        rows.forEach(function (row, i) {
            if (rowIsBlank(row)) {
                return;
            }
            var value = row.value.trim();
            if (value === "") {
                errors[i] = "Enter a value.";
                return;
            }
            if (own(seen, value)) {
                errors[i] = "This value is already used.";
                return;
            }
            seen[value] = true;
        });
        return errors;
    }

    // optionsBody builds the API options from the rows: trimmed, blank rows
    // dropped, empty labels left out. Returns {ok, options} or {ok: false,
    // error, errors}.
    function optionsBody(rows) {
        var errors = rowErrors(rows);
        var first = Object.keys(errors)[0];
        if (first !== undefined) {
            return { ok: false, error: "Option " + (Number(first) + 1) + ": " + errors[first], errors: errors };
        }
        var options = [];
        rows.forEach(function (row) {
            if (rowIsBlank(row)) {
                return;
            }
            var o = { value: row.value.trim() };
            var label = row.label.trim();
            if (label !== "") {
                o.label = label;
            }
            var labels = {};
            var any = false;
            Object.keys(row.labels).forEach(function (k) {
                var text = String(row.labels[k]).trim();
                if (text !== "") {
                    labels[k] = text;
                    any = true;
                }
            });
            if (any) {
                o.labels = labels;
            }
            options.push(o);
        });
        return { ok: true, options: options };
    }

    // labelKey is the row's labels key for lang, matching the key case-insensitively
    // (the server stores the store's spelling).
    function labelKey(row, lang) {
        var keys = Object.keys(row.labels);
        for (var i = 0; i < keys.length; i++) {
            if (keys[i].toLowerCase() === lang.toLowerCase()) {
                return keys[i];
            }
        }
        return lang;
    }

    function iconHTML(id, fallback) {
        return root.ShopandaTreeDrag ? root.ShopandaTreeDrag.iconSVG(id) : fallback;
    }

    function rowHTML(row, i, count, languages, error) {
        var n = i + 1;
        var invalid = error ? ' aria-invalid="true"' : "";
        var html = '<tr data-opt-row="' + i + '">' +
            '<td><input data-opt-field="value" data-row="' + i + '" value="' + esc(row.value) + '" aria-label="Option ' + n + ' value"' + invalid + ">" +
            (error ? ' <span class="attribute-option-error" role="alert">' + esc(error) + "</span>" : "") + "</td>" +
            '<td><input data-opt-field="label" data-row="' + i + '" value="' + esc(row.label) + '" aria-label="Option ' + n + ' default label"></td>';
        languages.forEach(function (lang) {
            var key = labelKey(row, lang);
            html += '<td><input data-opt-field="lang" data-lang="' + esc(key) + '" data-row="' + i + '" value="' + esc(own(row.labels, key) ? row.labels[key] : "") +
                '" aria-label="Option ' + n + " label " + esc(lang) + '" lang="' + esc(lang) + '"></td>';
        });
        html += '<td class="attribute-option-actions">' +
            '<button type="button" class="admin-icon-button tree-move-btn" data-opt-move="-1" data-row="' + i + '" aria-label="Move option ' + n + ' up" title="Move option ' + n + ' up"' + (i === 0 ? " disabled" : "") + ">" + iconHTML("arrow-up", "&uarr;") + "</button> " +
            '<button type="button" class="admin-icon-button tree-move-btn" data-opt-move="1" data-row="' + i + '" aria-label="Move option ' + n + ' down" title="Move option ' + n + ' down"' + (i === count - 1 ? " disabled" : "") + ">" + iconHTML("arrow-down", "&darr;") + "</button> " +
            '<button type="button" class="admin-button-danger admin-icon-button" data-opt-remove data-row="' + i + '" aria-label="Remove option ' + n + '" title="Remove option ' + n + '">' + iconHTML("x", "&times;") + "</button>" +
            "</td></tr>";
        return html;
    }

    // renderEditor is the table for rows with one label column per language.
    function renderEditor(rows, languages, errors) {
        languages = languages || [];
        errors = errors || {};
        var html = '<table class="admin-table attribute-options-table"><thead><tr><th scope="col">Value</th><th scope="col">Default label</th>';
        languages.forEach(function (lang) {
            html += '<th scope="col">Label ' + esc(lang) + "</th>";
        });
        html += '<th scope="col" aria-label="Actions"></th></tr></thead><tbody>';
        rows.forEach(function (row, i) {
            html += rowHTML(row, i, rows.length, languages, errors[i]);
        });
        if (rows.length === 0) {
            html += '<tr><td colspan="' + (languages.length + 3) + '">No options yet.</td></tr>';
        }
        html += "</tbody></table>" +
            '<button type="button" class="admin-icon-button" data-opt-add aria-label="Add option" title="Add option">' + iconHTML("plus", "+") + "</button>";
        return html;
    }

    // mount renders the editor into container. opts: options (from the API),
    // languages (store languages). Returns {rows(), body()}.
    function mount(container, opts) {
        opts = opts || {};
        var rows = rowsFromOptions(opts.options);
        var languages = Array.isArray(opts.languages) ? opts.languages : [];
        var errors = {};

        function paint(focus) {
            container.innerHTML = renderEditor(rows, languages, errors);
            if (focus) {
                var el = container.querySelector(focus);
                if (el && el.focus) {
                    el.focus();
                }
            }
        }

        container.addEventListener("input", function (e) {
            var t = e.target;
            var i = Number(t.getAttribute("data-row"));
            var field = t.getAttribute("data-opt-field");
            if (!field || !rows[i]) {
                return;
            }
            if (field === "lang") {
                rows[i].labels[t.getAttribute("data-lang")] = t.value;
            } else {
                rows[i][field] = t.value;
            }
        });

        container.addEventListener("click", function (e) {
            var btn = e.target.closest("button");
            if (!btn || !container.contains(btn)) {
                return;
            }
            var i = Number(btn.getAttribute("data-row"));
            if (btn.hasAttribute("data-opt-add")) {
                rows.push(emptyRow());
                errors = {};
                paint('[data-opt-field="value"][data-row="' + (rows.length - 1) + '"]');
            } else if (btn.hasAttribute("data-opt-remove")) {
                rows = removeRow(rows, i);
                errors = {};
                paint("[data-opt-add]");
            } else if (btn.hasAttribute("data-opt-move")) {
                var delta = Number(btn.getAttribute("data-opt-move"));
                rows = moveRow(rows, i, delta);
                errors = {};
                paint('[data-opt-move="' + delta + '"][data-row="' + (i + delta) + '"]');
            }
        });

        paint();
        return {
            rows: function () {
                return rows;
            },
            // body is optionsBody of the current rows; on a problem the rows
            // are painted with their errors.
            body: function () {
                var built = optionsBody(rows);
                errors = built.ok ? {} : built.errors;
                if (!built.ok) {
                    paint();
                }
                return built;
            }
        };
    }

    // PR-1957: extension enum fields keep validation.options as the value
    // list and validation.option_labels beside it, keyed by value.
    function optionsFromEnum(validation) {
        var v = validation || {};
        var labels = v.option_labels || {};
        return (Array.isArray(v.options) ? v.options : []).map(function (value) {
            var entry = labels[value] || {};
            return { value: value, label: entry.label || "", labels: entry.labels || null };
        });
    }

    function enumFromOptions(options) {
        var values = [];
        // No prototype, so a value named like an object property is kept.
        var labels = Object.create(null);
        options.forEach(function (o) {
            values.push(o.value);
            if (o.label || o.labels) {
                // optionsBody leaves out empty texts; JSON drops undefined.
                labels[o.value] = { label: o.label, labels: o.labels };
            }
        });
        return { options: values, option_labels: labels };
    }

    var api = {
        optionsFromEnum: optionsFromEnum,
        enumFromOptions: enumFromOptions,
        rowsFromOptions: rowsFromOptions,
        moveRow: moveRow,
        removeRow: removeRow,
        rowErrors: rowErrors,
        optionsBody: optionsBody,
        renderEditor: renderEditor,
        mount: mount
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaAttributeOptions = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
