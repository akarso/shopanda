// bulk_prices_grid.js: the Bulk Prices screen as a paged grid with one Save
// (PR-1972b). One request per page (GET /admin/prices) carries each row's
// price and scope; SKU and product filters and paging run on the server.
// Each input remembers its loaded value: a changed row is marked and can be
// undone, and Save changes sends only the changed rows in one request
// (PUT /admin/prices/batch), all or nothing. Paging or filtering with
// unsaved changes asks first. Loaded before admin.js; uses
// ShopandaProductGridPicker's paging helpers and ShopandaAdminFeedback.
(function (root) {
    "use strict";

    var DEBOUNCE_MS = 300;
    var INVALID_MESSAGE = "Enter a whole number, 0 or more.";

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function paging() {
        return root.ShopandaProductGridPicker;
    }

    // createState is the grid's page, filters and edits. loaded holds each
    // row's price as text ("" = no own price); edits the changed values.
    function createState() {
        return {
            offset: 0, limit: 20, sku: "", product: "",
            rows: [], total: 0, loaded: {}, edits: {}, errors: {},
            ask: null, message: null
        };
    }

    function queryURL(state) {
        var url = "/admin/prices?offset=" + state.offset + "&limit=" + state.limit;
        if (state.sku.trim()) {
            url += "&sku=" + encodeURIComponent(state.sku.trim());
        }
        if (state.product.trim()) {
            url += "&product=" + encodeURIComponent(state.product.trim());
        }
        return url;
    }

    // setRows loads a page. Edits never carry over: they are saved or
    // discarded before the page or filter changes.
    function setRows(state, rows, total) {
        state.rows = rows || [];
        state.total = Number(total) || 0;
        state.loaded = {};
        for (var i = 0; i < state.rows.length; i++) {
            var r = state.rows[i];
            state.loaded[r.variant_id] = r.price && r.price.amount != null ? String(r.price.amount) : "";
        }
    }

    function isWhole(value) {
        return /^\d+$/.test(String(value));
    }

    function shownValue(state, vid) {
        return Object.prototype.hasOwnProperty.call(state.edits, vid) ? state.edits[vid] : (state.loaded[vid] || "");
    }

    function isDirty(state, vid) {
        return Object.prototype.hasOwnProperty.call(state.edits, vid);
    }

    // setValue records what the input holds; the loaded value is no edit.
    function setValue(state, vid, value) {
        var v = String(value == null ? "" : value).trim();
        if (v === state.loaded[vid]) {
            delete state.edits[vid];
        } else {
            state.edits[vid] = v;
        }
        delete state.errors[vid];
    }

    // settleValue applies the leave-the-input rules and returns the value to
    // show: empty restores the loaded price, and so does 0 over a non-zero
    // price (a real 0 stays on a row that was 0 or had no price).
    function settleValue(state, vid, value) {
        var loaded = state.loaded[vid] || "";
        var v = String(value == null ? "" : value).trim();
        if (v === "" || (isWhole(v) && Number(v) === 0 && loaded !== "" && Number(loaded) !== 0)) {
            v = loaded;
        }
        setValue(state, vid, v);
        return shownValue(state, vid);
    }

    function undo(state, vid) {
        delete state.edits[vid];
        delete state.errors[vid];
    }

    function discard(state) {
        state.edits = {};
        state.errors = {};
    }

    // changedIDs lists the changed rows in page order.
    function changedIDs(state) {
        var out = [];
        for (var i = 0; i < state.rows.length; i++) {
            if (isDirty(state, state.rows[i].variant_id)) {
                out.push(state.rows[i].variant_id);
            }
        }
        return out;
    }

    // markInvalid flags changed rows that are not a whole number ≥ 0 and
    // returns how many there are.
    function markInvalid(state) {
        var ids = changedIDs(state);
        var n = 0;
        for (var i = 0; i < ids.length; i++) {
            if (!isWhole(state.edits[ids[i]])) {
                state.errors[ids[i]] = INVALID_MESSAGE;
                n++;
            }
        }
        return n;
    }

    // saveBody is the batch request: only the changed rows.
    function saveBody(state, scope) {
        var ids = changedIDs(state);
        return {
            store_id: (scope && scope.store_id) || "",
            currency: (scope && scope.currency) || "",
            prices: ids.map(function (vid) {
                return { variant_id: vid, amount: Number(state.edits[vid]) };
            })
        };
    }

    // applyRefusal marks the rows a refused save names.
    function applyRefusal(state, body) {
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows)) {
            return 0;
        }
        for (var i = 0; i < rows.length; i++) {
            if (rows[i] && rows[i].variant_id) {
                state.errors[rows[i].variant_id] = String(rows[i].message || "Not saved");
            }
        }
        return rows.length;
    }

    function scopeBadgeHTML(row) {
        if (row.price_scope === "store") {
            return '<span class="settings-scope-badge settings-scope-badge-store">Store override</span>';
        }
        if (row.price_scope === "global") {
            return '<span class="settings-scope-badge settings-scope-badge-global">Global</span>';
        }
        var html = '<span class="settings-scope-badge settings-scope-badge-draft">Unset</span>';
        if (row.global_fallback && row.global_fallback.amount != null) {
            html += ' <span class="settings-scope-note">Global fallback ' + esc(String(row.global_fallback.amount)) + "</span>";
        }
        return html;
    }

    // markHTML is the changed-row marker and undo button, and any error.
    function markHTML(state, row) {
        var vid = row.variant_id;
        var html = "";
        if (isDirty(state, vid)) {
            var label = esc(row.sku || vid);
            html += ' <span class="badge badge-warning" data-price-unsaved>Unsaved</span>' +
                ' <button type="button" class="secondary admin-icon-button" data-price-undo="' + esc(vid) + '"' +
                ' aria-label="Undo price change for ' + label + '" title="Undo price change for ' + label + '">↺</button>';
        }
        if (state.errors[vid]) {
            html += ' <small class="bulk-price-error" role="alert">' + esc(state.errors[vid]) + "</small>";
        }
        return html;
    }

    function inputAttrs(state, vid) {
        return {
            "class": "bulk-price-input" + (isDirty(state, vid) ? " is-dirty" : "") + (state.errors[vid] ? " is-invalid" : ""),
            "aria-invalid": state.errors[vid] ? "true" : "false"
        };
    }

    function rowHTML(state, row, opts) {
        var vid = row.variant_id;
        var attrs = inputAttrs(state, vid);
        var placeholder = state.loaded[vid] === "" && row.global_fallback && row.global_fallback.amount != null ? String(row.global_fallback.amount) : "";
        return '<tr data-price-row="' + esc(vid) + '">' +
            "<td>" + esc(row.sku) + "</td><td>" + esc(row.product_name) + "</td><td>" + esc(row.variant_name) + "</td>" +
            '<td><input type="text" inputmode="numeric" autocomplete="off" data-price-input="' + esc(vid) + '"' +
            ' class="' + attrs["class"] + '" aria-invalid="' + attrs["aria-invalid"] + '"' +
            ' aria-label="Price for ' + esc(row.sku || vid) + '" value="' + esc(shownValue(state, vid)) + '"' +
            (placeholder ? ' placeholder="' + esc(placeholder) + '"' : "") + (opts.canWrite ? "" : " disabled") + ">" +
            '<span data-price-mark="' + esc(vid) + '">' + markHTML(state, row) + "</span></td>" +
            "<td>" + scopeBadgeHTML(row) + "</td></tr>";
    }

    function alertHTML(message) {
        if (!message) {
            return "";
        }
        var fb = root.ShopandaAdminFeedback;
        if (fb && fb.adminAlertHTML) {
            return fb.adminAlertHTML(message.text, message.tone);
        }
        return "<p" + (message.tone === "danger" ? ' role="alert"' : "") + ">" + esc(message.text) + "</p>";
    }

    // saveBarHTML is the sticky bar: the change count with Save and Discard,
    // or, when a page or filter change waits, the ask (save, discard, stay).
    function saveBarHTML(state) {
        var n = changedIDs(state).length;
        if (!n) {
            return "";
        }
        var text = n + " unsaved change" + (n === 1 ? "" : "s");
        if (state.ask) {
            text = "You have " + text + ". Save or discard them before you " + state.ask.label + ".";
        }
        return '<span role="status" aria-live="polite" data-price-count>' + esc(text) + "</span> " +
            '<button type="button" data-price-save>Save changes</button> ' +
            '<button type="button" class="secondary" data-price-discard>Discard</button>' +
            (state.ask ? ' <button type="button" class="secondary" data-price-stay>Stay</button>' : "");
    }

    function pagerHTML(state) {
        var info = paging().pageInfo(state, state.total);
        var sizes = paging().PAGE_SIZES;
        var html = '<div class="product-grid-picker-pager">' +
            '<button type="button" class="secondary" data-price-page="prev"' + (info.hasPrev ? "" : " disabled") + ">Previous</button> " +
            "<span>Page " + info.page + " of " + info.pages + " (" + info.total + " variants)</span> " +
            '<button type="button" class="secondary" data-price-page="next"' + (info.hasNext ? "" : " disabled") + ">Next</button> " +
            '<label>Per page<select data-price-page-size>';
        for (var i = 0; i < sizes.length; i++) {
            html += '<option value="' + sizes[i] + '"' + (sizes[i] === state.limit ? " selected" : "") + ">" + sizes[i] + "</option>";
        }
        return html + "</select></label></div>";
    }

    // gridHTML renders filters, table, pager, message and save bar. opts:
    // {currency, minorExample, canWrite, loading, error}.
    function gridHTML(state, opts) {
        var html = '<div class="product-grid-picker-filters">' +
            '<label>SKU<input type="search" data-price-filter="sku" value="' + esc(state.sku) + '" autocomplete="off"></label>' +
            '<label>Product<input type="search" data-price-filter="product" value="' + esc(state.product) + '" autocomplete="off"></label>' +
            "</div>";
        html += '<table class="admin-table admin-table-list"><thead><tr>' +
            '<th scope="col">SKU</th><th scope="col">Product</th><th scope="col">Variant</th>' +
            '<th scope="col">Price in ' + esc(opts.currency) + ", smallest unit (" + esc(opts.minorExample || "") + ')</th><th scope="col">Scope</th>' +
            "</tr></thead><tbody>";
        if (opts.error) {
            html += '<tr><td colspan="5" role="alert">' + esc(opts.error) + "</td></tr>";
        } else if (opts.loading) {
            html += '<tr><td colspan="5">Loading prices…</td></tr>';
        } else if (!state.rows.length) {
            html += '<tr><td colspan="5" class="admin-muted">No variants found.</td></tr>';
        } else {
            for (var i = 0; i < state.rows.length; i++) {
                html += rowHTML(state, state.rows[i], opts);
            }
        }
        html += "</tbody></table>" + pagerHTML(state);
        html += '<div data-price-msg>' + alertHTML(state.message) + "</div>";
        if (opts.canWrite) {
            html += '<div class="bulk-price-savebar" data-price-savebar>' + saveBarHTML(state) + "</div>";
        }
        return html;
    }

    function rowByID(state, vid) {
        for (var i = 0; i < state.rows.length; i++) {
            if (state.rows[i].variant_id === vid) {
                return state.rows[i];
            }
        }
        return null;
    }

    // mount renders the grid in opts.host and wires it. opts: {host, api,
    // scope: {store_id, currency}, canWrite, minorExample, setTimeout,
    // clearTimeout}. Returns {reload, changeCount, state}.
    function mount(opts) {
        var state = createState();
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var timer = null;
        var seq = 0;
        var saving = false;
        var view = { currency: opts.scope.currency, minorExample: opts.minorExample, canWrite: !!opts.canWrite };

        function paint(extra) {
            var o = { currency: view.currency, minorExample: view.minorExample, canWrite: view.canWrite };
            if (extra) {
                o.loading = extra.loading;
                o.error = extra.error;
            }
            opts.host.innerHTML = gridHTML(state, o);
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && !body.error ? body.data : null;
                if (!data || !Array.isArray(data.rows)) {
                    setRows(state, [], 0);
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have products access." : ((body && body.error && body.error.message) || "Failed to load bulk prices.") });
                    return;
                }
                setRows(state, data.rows, data.total);
                if (!state.rows.length && state.offset > 0) {
                    state.offset = Math.max(0, state.offset - state.limit);
                    return load();
                }
                paint();
            }, function () {
                if (mine === seq) {
                    paint({ error: "Failed to load bulk prices." });
                }
            });
        }

        function refreshRow(vid) {
            var row = rowByID(state, vid);
            var input = opts.host.querySelector('[data-price-input="' + vid + '"]');
            var mark = opts.host.querySelector('[data-price-mark="' + vid + '"]');
            if (!row || !input || !mark) {
                return;
            }
            var attrs = inputAttrs(state, vid);
            input.setAttribute("class", attrs["class"]);
            input.setAttribute("aria-invalid", attrs["aria-invalid"]);
            mark.innerHTML = markHTML(state, row);
            bindUndo(mark);
        }

        function refreshBar() {
            var bar = opts.host.querySelector("[data-price-savebar]");
            if (!bar) {
                return;
            }
            bar.innerHTML = saveBarHTML(state);
            bindBar(bar);
        }

        function setMessage(text, tone) {
            state.message = text ? { text: text, tone: tone } : null;
            var slot = opts.host.querySelector("[data-price-msg]");
            if (slot) {
                slot.innerHTML = alertHTML(state.message);
            }
        }

        // request runs action now, or asks first when there are changes.
        function request(label, action, revert) {
            if (!changedIDs(state).length) {
                action();
                return;
            }
            state.ask = { label: label, action: action, revert: revert };
            refreshBar();
        }

        function runAsk() {
            var ask = state.ask;
            state.ask = null;
            if (ask) {
                ask.action();
            }
        }

        function save() {
            if (saving || !changedIDs(state).length) {
                return;
            }
            var bad = markInvalid(state);
            if (bad) {
                state.ask = null;
                state.message = { text: bad + " price" + (bad === 1 ? " is" : "s are") + " not a whole number, 0 or more. Nothing was saved.", tone: "danger" };
                paint();
                return;
            }
            saving = true;
            var body = saveBody(state, opts.scope);
            opts.api("/admin/prices/batch", { method: "PUT", body: JSON.stringify(body) }).then(function (resp) {
                saving = false;
                if (!resp || resp.error) {
                    applyRefusal(state, resp);
                    state.ask = null;
                    state.message = { text: (resp && resp.error && resp.error.message) || "Save failed. Nothing was saved.", tone: "danger" };
                    paint();
                    return;
                }
                var n = body.prices.length;
                state.message = { text: "Saved " + n + " price" + (n === 1 ? "" : "s") + ".", tone: "success" };
                discard(state);
                if (state.ask) {
                    runAsk();
                } else {
                    load();
                }
            }, function () {
                saving = false;
                state.ask = null;
                state.message = { text: "Save failed. Nothing was saved.", tone: "danger" };
                paint();
            });
        }

        function bindUndo(scopeEl) {
            Array.prototype.forEach.call(scopeEl.querySelectorAll("[data-price-undo]"), function (btn) {
                btn.addEventListener("click", function () {
                    var vid = btn.getAttribute("data-price-undo");
                    undo(state, vid);
                    var input = opts.host.querySelector('[data-price-input="' + vid + '"]');
                    if (input) {
                        input.value = shownValue(state, vid);
                    }
                    refreshRow(vid);
                    refreshBar();
                    if (input) {
                        input.focus();
                    }
                });
            });
        }

        function bindBar(bar) {
            var saveBtn = bar.querySelector("[data-price-save]");
            if (saveBtn) {
                saveBtn.addEventListener("click", save);
            }
            var discardBtn = bar.querySelector("[data-price-discard]");
            if (discardBtn) {
                discardBtn.addEventListener("click", function () {
                    discard(state);
                    state.message = null;
                    if (state.ask) {
                        runAsk();
                    } else {
                        paint();
                    }
                });
            }
            var stay = bar.querySelector("[data-price-stay]");
            if (stay) {
                stay.addEventListener("click", function () {
                    var ask = state.ask;
                    state.ask = null;
                    if (ask && ask.revert) {
                        ask.revert();
                    }
                    refreshBar();
                });
            }
        }

        function bind() {
            var host = opts.host;
            Array.prototype.forEach.call(host.querySelectorAll("[data-price-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-price-filter");
                    var value = String(input.value || "");
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        request("filter the list", function () {
                            state[key] = value;
                            state.offset = 0;
                            load().then(function () {
                                var again = opts.host.querySelector('[data-price-filter="' + key + '"]');
                                if (again) {
                                    again.focus();
                                }
                            });
                        }, function () {
                            var el = opts.host.querySelector('[data-price-filter="' + key + '"]');
                            if (el) {
                                el.value = state[key];
                            }
                        });
                    }, DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-price-page]"), function (btn) {
                btn.addEventListener("click", function () {
                    var dir = btn.getAttribute("data-price-page") === "next" ? 1 : -1;
                    request("change the page", function () {
                        paging().step(state, dir, state.total);
                        load();
                    });
                });
            });
            var size = host.querySelector("[data-price-page-size]");
            if (size) {
                size.addEventListener("change", function () {
                    var value = size.value;
                    request("change the page size", function () {
                        paging().setPageSize(state, value);
                        load();
                    }, function () {
                        size.value = String(state.limit);
                    });
                });
            }
            Array.prototype.forEach.call(host.querySelectorAll("[data-price-input]"), function (input) {
                var vid = input.getAttribute("data-price-input");
                input.addEventListener("input", function () {
                    setValue(state, vid, input.value);
                    refreshRow(vid);
                    refreshBar();
                });
                input.addEventListener("blur", function () {
                    input.value = settleValue(state, vid, input.value);
                    refreshRow(vid);
                    refreshBar();
                });
                input.addEventListener("keydown", function (e) {
                    if (e && e.key === "Escape") {
                        undo(state, vid);
                        input.value = shownValue(state, vid);
                        refreshRow(vid);
                        refreshBar();
                    }
                });
            });
            bindUndo(host);
            var bar = host.querySelector("[data-price-savebar]");
            if (bar) {
                bindBar(bar);
            }
        }

        paint({ loading: true });
        load();
        return {
            reload: load,
            state: state,
            changeCount: function () { return changedIDs(state).length; }
        };
    }

    var api = {
        DEBOUNCE_MS: DEBOUNCE_MS,
        INVALID_MESSAGE: INVALID_MESSAGE,
        createState: createState,
        queryURL: queryURL,
        setRows: setRows,
        setValue: setValue,
        settleValue: settleValue,
        undo: undo,
        discard: discard,
        changedIDs: changedIDs,
        markInvalid: markInvalid,
        saveBody: saveBody,
        applyRefusal: applyRefusal,
        gridHTML: gridHTML,
        saveBarHTML: saveBarHTML,
        mount: mount
    };

    root.ShopandaBulkPricesGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
