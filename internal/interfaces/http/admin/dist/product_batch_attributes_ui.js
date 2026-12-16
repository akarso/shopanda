// product_batch_attributes_ui.js — Product list "Update attributes" (PR-1985).
// Select products in the list, tick "Change" next to each attribute to write,
// and every selected product gets those values. Unticked attributes stay as
// they are. The first row sets the product tax class (PR-1913j) when the
// server lists tax_classes. Loaded before admin.js; also CommonJS-exported
// for Node tests.
(function (root) {
    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function valueControlHTML(attr, label) {
        var name = 'data-batch-value="' + esc(attr.code) + '" aria-label="' + label + ' value"';
        if (attr.type === "number") {
            return '<input type="number" step="any" ' + name + ' disabled>';
        }
        if (attr.type === "boolean") {
            return '<select ' + name + ' disabled><option value="true">Yes</option><option value="false">No</option></select>';
        }
        if (attr.type === "select") {
            var html = '<select ' + name + ' disabled>';
            if (!attr.required) {
                html += '<option value="">(empty)</option>';
            }
            var opts = attr.options || [];
            for (var i = 0; i < opts.length; i++) {
                html += '<option value="' + esc(opts[i]) + '">' + esc(opts[i]) + '</option>';
            }
            return html + '</select>';
        }
        return '<input type="text" ' + name + ' disabled>';
    }

    var TAX_CLASS_NAMES = { standard: "Standard", reduced: "Reduced", zero: "Zero", digital: "Digital" };

    // taxClassRowHTML is the "Tax class" row: "Shop default" plus the classes.
    function taxClassRowHTML(taxClasses) {
        var html = '<tr>' +
            '<td><label><input type="checkbox" data-batch-tax-change aria-label="Change Tax class"> Change</label></td>' +
            '<td>Tax class</td>' +
            '<td><select data-batch-tax-value aria-label="Tax class value" disabled>' +
            '<option value="">Shop default</option>';
        for (var i = 0; i < taxClasses.length; i++) {
            var cls = String(taxClasses[i]);
            html += '<option value="' + esc(cls) + '">' + esc(TAX_CLASS_NAMES[cls] || cls) + '</option>';
        }
        return html + '</select></td></tr>';
    }

    // formHTML renders one row per attribute: a "Change" checkbox and the
    // value control (disabled until Change is ticked). taxClasses (optional)
    // adds the "Tax class" row first.
    function formHTML(attrs, selectedCount, taxClasses) {
        attrs = attrs || [];
        taxClasses = taxClasses || [];
        var rows = attrs.length + (taxClasses.length ? 1 : 0);
        var html = '<form data-batch-attributes-form>' +
            '<h3>Update attributes on ' + esc(String(selectedCount)) + ' selected product' + (selectedCount === 1 ? '' : 's') + '</h3>' +
            '<p>Tick "Change" next to each attribute to write. Other attributes stay as they are on each product.</p>';
        if (!rows) {
            html += '<p>No attributes defined yet.</p>';
        } else {
            html += '<table class="admin-table"><thead><tr><th scope="col">Change</th><th scope="col">Attribute</th><th scope="col">Value</th></tr></thead><tbody>';
            if (taxClasses.length) {
                html += taxClassRowHTML(taxClasses);
            }
            for (var i = 0; i < attrs.length; i++) {
                var a = attrs[i];
                var label = esc(a.label || a.code);
                html += '<tr>' +
                    '<td><label><input type="checkbox" data-batch-change="' + esc(a.code) + '" aria-label="Change ' + label + '"> Change</label></td>' +
                    '<td>' + label + (a.required ? ' (required)' : '') + '</td>' +
                    '<td>' + valueControlHTML(a, label) + '</td>' +
                    '</tr>';
            }
            html += '</tbody></table>';
        }
        html += '<p><button type="submit"' + (rows ? '' : ' disabled') + '>Apply to selected</button> ' +
            '<button type="button" data-batch-cancel>Cancel</button></p>' +
            '</form>';
        return html;
    }

    // buildAttributes turns form entries ({code: {change, value}}) into the
    // request map. Only ticked attributes are included. Empty number or empty
    // select means "no value" (null); the server rejects that for required
    // attributes.
    function buildAttributes(attrs, entries) {
        var built = collectAttributes(attrs, entries);
        if (built.ok && built.count === 0) {
            return { ok: false, error: "Tick \"Change\" next to at least one attribute." };
        }
        return built.ok ? { ok: true, attributes: built.attributes } : built;
    }

    // buildRequest is buildAttributes plus the tax class entry
    // ({change, value}); tax_class is sent only when its Change is ticked.
    function buildRequest(attrs, entries, taxEntry) {
        var built = collectAttributes(attrs, entries);
        if (!built.ok) {
            return built;
        }
        var taxChange = !!(taxEntry && taxEntry.change);
        if (built.count === 0 && !taxChange) {
            return { ok: false, error: "Tick \"Change\" next to at least one attribute or the tax class." };
        }
        var body = { attributes: built.attributes };
        if (taxChange) {
            body.tax_class = taxEntry.value == null ? "" : String(taxEntry.value);
        }
        return { ok: true, body: body };
    }

    function collectAttributes(attrs, entries) {
        var out = {};
        var count = 0;
        attrs = attrs || [];
        entries = entries || {};
        for (var i = 0; i < attrs.length; i++) {
            var a = attrs[i];
            var e = entries[a.code];
            if (!e || !e.change) {
                continue;
            }
            var raw = e.value == null ? "" : String(e.value);
            var v;
            if (a.type === "number") {
                if (raw.trim() === "") {
                    v = null;
                } else {
                    v = Number(raw);
                    if (!isFinite(v)) {
                        return { ok: false, error: (a.label || a.code) + " must be a number." };
                    }
                }
            } else if (a.type === "boolean") {
                v = raw === "true";
            } else if (a.type === "select") {
                v = raw === "" ? null : raw;
            } else {
                v = raw;
            }
            out[a.code] = v;
            count++;
        }
        return { ok: true, attributes: out, count: count };
    }

    function readTaxEntry(form) {
        var change = form.querySelector("[data-batch-tax-change]");
        var value = form.querySelector("[data-batch-tax-value]");
        return {
            change: !!(change && change.checked),
            value: value ? value.value : ""
        };
    }

    function readEntries(form, attrs) {
        var entries = {};
        attrs = attrs || [];
        for (var i = 0; i < attrs.length; i++) {
            var code = attrs[i].code;
            var change = form.querySelector('[data-batch-change="' + cssEscape(code) + '"]');
            var value = form.querySelector('[data-batch-value="' + cssEscape(code) + '"]');
            entries[code] = {
                change: !!(change && change.checked),
                value: value ? value.value : ""
            };
        }
        return entries;
    }

    function cssEscape(s) {
        return String(s).replace(/["\\]/g, "\\$&");
    }

    function selectedIDs(gridBox) {
        var boxes = gridBox.querySelectorAll("[data-batch-product-id]");
        var ids = [];
        for (var i = 0; i < boxes.length; i++) {
            if (boxes[i].checked) {
                ids.push(boxes[i].getAttribute("data-batch-product-id"));
            }
        }
        return ids;
    }

    function toolbarHTML() {
        return '<p class="batch-attributes-toolbar">' +
            '<button type="button" data-batch-open disabled>Update attributes</button> ' +
            '<span data-batch-count aria-live="polite">0 selected</span></p>' +
            '<div data-batch-panel></div>';
    }

    // mount wires the toolbar, row checkboxes and the form.
    // opts: host, gridBox, msgBox, api(url, options) → Promise<body>,
    // errorMessage(body|err, fallback), optional selection
    // ({ has, set, list, size, clear }) shared across list pages (PR-2111).
    // Without a selection only the ticked rows on this page count.
    // After a save the selection clears.
    function mount(opts) {
        var host = opts.host;
        var gridBox = opts.gridBox;
        var selection = opts.selection || null;
        host.innerHTML = toolbarHTML();
        var openBtn = host.querySelector("[data-batch-open]");
        var countEl = host.querySelector("[data-batch-count]");
        var panel = host.querySelector("[data-batch-panel]");
        var rows = gridBox.querySelectorAll("[data-batch-product-id]");

        function currentIDs() {
            return selection ? selection.list() : selectedIDs(gridBox);
        }

        function syncRow(box) {
            if (selection) {
                selection.set(box.getAttribute("data-batch-product-id"), box.checked);
            }
        }

        function setMessage(text, isError) {
            if (!opts.msgBox) {
                return;
            }
            opts.msgBox.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status"') + '>' + esc(text) + '</p>' : '';
        }

        function refreshCount() {
            var n = currentIDs().length;
            countEl.textContent = n + " selected";
            openBtn.disabled = n === 0;
        }

        var selectAll = gridBox.querySelector("[data-batch-select-all]");
        var allOnPage = rows.length > 0;
        for (var s = 0; s < rows.length; s++) {
            if (selection) {
                rows[s].checked = selection.has(rows[s].getAttribute("data-batch-product-id"));
            }
            allOnPage = allOnPage && rows[s].checked;
        }
        if (selectAll) {
            selectAll.checked = allOnPage;
            selectAll.addEventListener("change", function () {
                for (var i = 0; i < rows.length; i++) {
                    rows[i].checked = selectAll.checked;
                    syncRow(rows[i]);
                }
                refreshCount();
            });
        }
        for (var r = 0; r < rows.length; r++) {
            rows[r].addEventListener("change", function () {
                syncRow(this);
                refreshCount();
            });
        }

        openBtn.addEventListener("click", function () {
            var ids = currentIDs();
            if (!ids.length) {
                return;
            }
            setMessage("", false);
            panel.innerHTML = '<p>Loading attributes…</p>';
            opts.api("/admin/products/batch-attributes").then(function (body) {
                var data = body && body.data;
                if (!data || !Array.isArray(data.attributes)) {
                    panel.innerHTML = '<p role="alert">' + esc(opts.errorMessage(body, "Failed to load attributes.")) + '</p>';
                    return;
                }
                if (data.max_products && ids.length > data.max_products) {
                    panel.innerHTML = '<p role="alert">Select at most ' + esc(String(data.max_products)) + ' products at once.</p>';
                    return;
                }
                showForm(data.attributes, ids, Array.isArray(data.tax_classes) ? data.tax_classes : []);
            }).catch(function (err) {
                panel.innerHTML = '<p role="alert">' + esc(opts.errorMessage(err, "Failed to load attributes.")) + '</p>';
            });
        });

        function showForm(attrs, ids, taxClasses) {
            panel.innerHTML = formHTML(attrs, ids.length, taxClasses);
            var form = panel.querySelector("[data-batch-attributes-form]");
            var taxChange = form.querySelector("[data-batch-tax-change]");
            if (taxChange && taxChange.addEventListener) {
                taxChange.addEventListener("change", function () {
                    var value = form.querySelector("[data-batch-tax-value]");
                    if (value) {
                        value.disabled = !this.checked;
                    }
                });
            }
            var changes = form.querySelectorAll("[data-batch-change]");
            for (var i = 0; i < changes.length; i++) {
                changes[i].addEventListener("change", function () {
                    var code = this.getAttribute("data-batch-change");
                    var value = form.querySelector('[data-batch-value="' + cssEscape(code) + '"]');
                    if (value) {
                        value.disabled = !this.checked;
                    }
                });
            }
            form.querySelector("[data-batch-cancel]").addEventListener("click", function () {
                panel.innerHTML = "";
            });
            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var built = buildRequest(attrs, readEntries(form, attrs), readTaxEntry(form));
                if (!built.ok) {
                    setMessage(built.error, true);
                    return;
                }
                var submit = form.querySelector('button[type="submit"]');
                submit.disabled = true;
                opts.api("/admin/products/batch-attributes", {
                    method: "POST",
                    body: JSON.stringify(Object.assign({ product_ids: ids }, built.body))
                }).then(function (body) {
                    if (!body || !body.data || body.error) {
                        submit.disabled = false;
                        setMessage(opts.errorMessage(body, "Failed to update attributes."), true);
                        return;
                    }
                    panel.innerHTML = "";
                    var n = body.data.updated || 0;
                    setMessage("Updated attributes on " + n + " product" + (n === 1 ? "" : "s") + ".", false);
                    if (selection) {
                        selection.clear();
                    }
                    for (var b = 0; b < rows.length; b++) {
                        rows[b].checked = false;
                    }
                    if (selectAll) {
                        selectAll.checked = false;
                    }
                    refreshCount();
                }).catch(function (err) {
                    submit.disabled = false;
                    setMessage(opts.errorMessage(err, "Failed to update attributes."), true);
                });
            });
        }

        refreshCount();
    }

    var api = {
        formHTML: formHTML,
        buildAttributes: buildAttributes,
        buildRequest: buildRequest,
        readEntries: readEntries,
        readTaxEntry: readTaxEntry,
        selectedIDs: selectedIDs,
        toolbarHTML: toolbarHTML,
        mount: mount
    };

    root.ShopandaProductBatchAttributesUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
