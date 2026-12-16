// admin_edit_grid.js: a paged admin grid with one editable number per row and
// one Save for all changes (PR-1972b, shared with Inventory in PR-1972c).
// Filters, sort and paging run on the server. Each input remembers its
// loaded value: a changed row is marked ("Unsaved", ↺ undo, Escape) and Save
// changes sends only the changed rows in one request. Paging, sorting or
// filtering with unsaved changes asks first (save, discard or stay).
// A screen passes a config (columns, filters, how to read a page and build
// the save request); see bulk_prices_grid.js and inventory_grid.js.
// Loaded before admin.js; uses ShopandaProductGridPicker's paging helpers
// and ShopandaAdminFeedback.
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

    function has(obj, key) {
        return Object.prototype.hasOwnProperty.call(obj, key);
    }

    // createState is the grid's page, filters, sort and edits. loaded holds
    // each row's value as text; edits the changed values; errors the row
    // messages.
    function createState(cfg) {
        var filters = {};
        (cfg.filters || []).concat(cfg.selects || []).forEach(function (f) {
            filters[f.key] = "";
        });
        return {
            offset: 0, limit: 20, filters: filters, sort: cfg.defaultSort || "", desc: false,
            rows: [], total: 0, loaded: {}, edits: {}, errors: {}, ask: null, message: null
        };
    }

    // queryURL is the list request: page, filters in config order, sort.
    function queryURL(state, cfg) {
        var url = cfg.path + "?offset=" + state.offset + "&limit=" + state.limit;
        (cfg.filters || []).concat(cfg.selects || []).forEach(function (f) {
            var v = String(state.filters[f.key] || "").trim();
            if (v) {
                url += "&" + f.key + "=" + encodeURIComponent(v);
            }
        });
        if (state.sort) {
            url += "&sort=" + (state.desc ? "-" : "") + encodeURIComponent(state.sort);
        }
        return url;
    }

    // setRows loads a page. Edits never carry over: they are saved or
    // discarded before the page, sort or filter changes.
    function setRows(state, rows, total, cfg) {
        state.rows = rows || [];
        state.total = Number(total) || 0;
        state.loaded = {};
        for (var i = 0; i < state.rows.length; i++) {
            state.loaded[cfg.idOf(state.rows[i])] = String(cfg.loadedOf(state.rows[i]));
        }
    }

    function isWhole(value) {
        return /^\d+$/.test(String(value));
    }

    function shownValue(state, id) {
        return has(state.edits, id) ? state.edits[id] : (has(state.loaded, id) ? state.loaded[id] : "");
    }

    function isDirty(state, id) {
        return has(state.edits, id);
    }

    // setValue records what the input holds; the loaded value is no edit.
    function setValue(state, id, value) {
        var v = String(value == null ? "" : value).trim();
        if (v === state.loaded[id]) {
            delete state.edits[id];
        } else {
            state.edits[id] = v;
        }
        delete state.errors[id];
    }

    // restoreEmpty is the base leave-the-input rule: empty puts the loaded
    // value back.
    function restoreEmpty(loaded, value) {
        return value === "" ? loaded : value;
    }

    // settleValue applies the screen's leave-the-input rule (default
    // restoreEmpty) and returns the value to show.
    function settleValue(state, id, value, settle) {
        var loaded = has(state.loaded, id) ? state.loaded[id] : "";
        var v = String(value == null ? "" : value).trim();
        setValue(state, id, (settle || restoreEmpty)(loaded, v));
        return shownValue(state, id);
    }

    function undo(state, id) {
        delete state.edits[id];
        delete state.errors[id];
    }

    function discard(state) {
        state.edits = {};
        state.errors = {};
    }

    // changedIDs lists the changed rows in page order.
    function changedIDs(state, cfg) {
        var out = [];
        for (var i = 0; i < state.rows.length; i++) {
            var id = cfg.idOf(state.rows[i]);
            if (isDirty(state, id)) {
                out.push(id);
            }
        }
        return out;
    }

    // markInvalid flags changed rows that are not a whole number ≥ 0 and
    // returns how many there are.
    function markInvalid(state, cfg) {
        var ids = changedIDs(state, cfg);
        var n = 0;
        for (var i = 0; i < ids.length; i++) {
            if (!isWhole(state.edits[ids[i]])) {
                state.errors[ids[i]] = INVALID_MESSAGE;
                n++;
            }
        }
        return n;
    }

    // applyRefusal marks the rows a refused save names (error.details.rows).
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

    function plural(n, noun) {
        return n + " " + (n === 1 ? noun[0] : noun[1]);
    }

    // markHTML is the changed-row marker and undo button, and any error.
    function markHTML(state, row, cfg) {
        var id = cfg.idOf(row);
        var html = "";
        if (isDirty(state, id)) {
            var label = esc(cfg.undoLabel(row));
            html += ' <span class="badge badge-warning" data-edit-unsaved>Unsaved</span>' +
                ' <button type="button" class="secondary admin-icon-button" data-edit-undo="' + esc(id) + '"' +
                ' aria-label="' + label + '" title="' + label + '">↺</button>';
        }
        if (state.errors[id]) {
            html += ' <small class="bulk-price-error" role="alert">' + esc(state.errors[id]) + "</small>";
        }
        return html;
    }

    function inputClass(state, id) {
        return "bulk-price-input" + (isDirty(state, id) ? " is-dirty" : "") + (state.errors[id] ? " is-invalid" : "");
    }

    // editCellHTML is the input (text with a numeric keyboard, so the mouse
    // wheel cannot change it) and its mark.
    function editCellHTML(state, row, cfg, canWrite) {
        var id = cfg.idOf(row);
        var placeholder = cfg.placeholderOf ? cfg.placeholderOf(row, state) : "";
        return '<input type="text" inputmode="numeric" autocomplete="off" data-edit-input="' + esc(id) + '"' +
            ' class="' + inputClass(state, id) + '" aria-invalid="' + (state.errors[id] ? "true" : "false") + '"' +
            ' aria-label="' + esc(cfg.inputLabel(row)) + '" value="' + esc(shownValue(state, id)) + '"' +
            (placeholder ? ' placeholder="' + esc(placeholder) + '"' : "") + (canWrite ? "" : " disabled") + ">" +
            '<span data-edit-mark="' + esc(id) + '">' + markHTML(state, row, cfg) + "</span>";
    }

    // saveBarHTML is the sticky bar: the change count with Save and Discard,
    // or, when a page, sort or filter change waits, the ask.
    function saveBarHTML(state, cfg) {
        var n = changedIDs(state, cfg).length;
        if (!n) {
            return "";
        }
        var text = plural(n, ["unsaved change", "unsaved changes"]);
        if (state.ask) {
            text = "You have " + text + ". Save or discard them before you " + state.ask.label + ".";
        }
        return '<span role="status" aria-live="polite" data-edit-count>' + esc(text) + "</span> " +
            '<button type="button" data-edit-save>Save changes</button> ' +
            '<button type="button" class="secondary" data-edit-discard>Discard</button>' +
            (state.ask ? ' <button type="button" class="secondary" data-edit-stay>Stay</button>' : "");
    }

    function pagerHTML(state, cfg) {
        var info = paging().pageInfo(state, state.total);
        var sizes = paging().PAGE_SIZES;
        var html = '<div class="product-grid-picker-pager">' +
            '<button type="button" class="secondary" data-edit-page="prev"' + (info.hasPrev ? "" : " disabled") + ">Previous</button> " +
            "<span>Page " + info.page + " of " + info.pages + " (" + info.total + " " + esc(cfg.rowNoun || "rows") + ")</span> " +
            '<button type="button" class="secondary" data-edit-page="next"' + (info.hasNext ? "" : " disabled") + ">Next</button> " +
            '<label>Per page<select data-edit-page-size>';
        for (var i = 0; i < sizes.length; i++) {
            html += '<option value="' + sizes[i] + '"' + (sizes[i] === state.limit ? " selected" : "") + ">" + sizes[i] + "</option>";
        }
        return html + "</select></label></div>";
    }

    // headHTML renders the column headers; a column with a sort key is a
    // button that sorts by it (again: reverses) and carries aria-sort.
    function headHTML(state, cfg) {
        var html = "<thead><tr>";
        cfg.columns.forEach(function (col) {
            var label = typeof col.label === "function" ? col.label() : col.label;
            if (!col.sort) {
                html += '<th scope="col">' + esc(label) + "</th>";
                return;
            }
            var active = state.sort === col.sort;
            var ariaSort = active ? (state.desc ? "descending" : "ascending") : "none";
            html += '<th scope="col" aria-sort="' + ariaSort + '"><button type="button" class="admin-sort-button" data-edit-sort="' + esc(col.sort) + '">' +
                esc(label) + (active ? (state.desc ? " ↓" : " ↑") : "") + "</button></th>";
        });
        return html + "</tr></thead>";
    }

    function filtersHTML(state, cfg) {
        var html = '<div class="product-grid-picker-filters">';
        (cfg.filters || []).forEach(function (f) {
            html += "<label>" + esc(f.label) + '<input type="search" data-edit-filter="' + esc(f.key) + '" value="' + esc(state.filters[f.key]) + '" autocomplete="off"></label>';
        });
        (cfg.selects || []).forEach(function (f) {
            html += "<label>" + esc(f.label) + '<select data-edit-select="' + esc(f.key) + '">';
            f.options.forEach(function (o) {
                html += '<option value="' + esc(o[0]) + '"' + (state.filters[f.key] === o[0] ? " selected" : "") + ">" + esc(o[1]) + "</option>";
            });
            html += "</select></label>";
        });
        return html + "</div>";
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

    // gridHTML renders filters, table, pager, message and save bar. view:
    // {canWrite, loading, error}.
    function gridHTML(state, cfg, view) {
        var cols = cfg.columns.length;
        var html = filtersHTML(state, cfg);
        html += '<table class="admin-table admin-table-list">' + headHTML(state, cfg) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!state.rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">' + esc(cfg.emptyText || "Nothing found.") + "</td></tr>";
        } else {
            for (var i = 0; i < state.rows.length; i++) {
                var row = state.rows[i];
                html += '<tr data-edit-row="' + esc(cfg.idOf(row)) + '">' +
                    cfg.cellsHTML(row, editCellHTML(state, row, cfg, view.canWrite), state).join("") + "</tr>";
            }
        }
        html += "</tbody></table>" + pagerHTML(state, cfg);
        html += "<div data-edit-msg>" + alertHTML(state.message) + "</div>";
        if (view.canWrite) {
            html += '<div class="bulk-price-savebar" data-edit-savebar>' + saveBarHTML(state, cfg) + "</div>";
        }
        return html;
    }

    function rowByID(state, cfg, id) {
        for (var i = 0; i < state.rows.length; i++) {
            if (cfg.idOf(state.rows[i]) === id) {
                return state.rows[i];
            }
        }
        return null;
    }

    // mount renders the grid in opts.host and wires it. opts: {host, api,
    // config, canWrite, setTimeout, clearTimeout}. The config gives path,
    // filters, selects, columns, defaultSort, idOf, loadedOf, cellsHTML,
    // inputLabel, undoLabel, placeholderOf, settle, readPage(data) →
    // {rows, total} or null, saveRequest(state, ids) → {path, method, body},
    // onRefusal(state, body), savedText(n), emptyText, rowNoun, loadError.
    // Returns {reload, changeCount, state}.
    function mount(opts) {
        var cfg = opts.config;
        var state = createState(cfg);
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var timer = null;
        var seq = 0;
        var saving = false;
        var canWrite = !!opts.canWrite;
        var loadError = cfg.loadError || "Failed to load.";

        function paint(extra) {
            var view = { canWrite: canWrite };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            opts.host.innerHTML = gridHTML(state, cfg, view);
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state, cfg)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var page = body && !body.error && body.data ? cfg.readPage(body.data) : null;
                if (!page) {
                    setRows(state, [], 0, cfg);
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have products access." : ((body && body.error && body.error.message) || loadError) });
                    return;
                }
                setRows(state, page.rows, page.total, cfg);
                if (!state.rows.length && state.offset > 0) {
                    state.offset = Math.max(0, state.offset - state.limit);
                    return load();
                }
                paint();
            }, function () {
                if (mine === seq) {
                    paint({ error: loadError });
                }
            });
        }

        function refreshRow(id) {
            var row = rowByID(state, cfg, id);
            var input = opts.host.querySelector('[data-edit-input="' + id + '"]');
            var mark = opts.host.querySelector('[data-edit-mark="' + id + '"]');
            if (!row || !input || !mark) {
                return;
            }
            input.setAttribute("class", inputClass(state, id));
            input.setAttribute("aria-invalid", state.errors[id] ? "true" : "false");
            mark.innerHTML = markHTML(state, row, cfg);
            bindUndo(mark);
        }

        function refreshBar() {
            var bar = opts.host.querySelector("[data-edit-savebar]");
            if (!bar) {
                return;
            }
            bar.innerHTML = saveBarHTML(state, cfg);
            bindBar(bar);
        }

        // request runs action now, or asks first when there are changes.
        function request(label, action, revert) {
            if (!changedIDs(state, cfg).length) {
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
            if (saving) {
                return;
            }
            var ids = changedIDs(state, cfg);
            var bad = markInvalid(state, cfg);
            if (bad) {
                state.ask = null;
                state.message = { text: plural(bad, cfg.noun) + (bad === 1 ? " is" : " are") + " not a whole number, 0 or more. Nothing was saved.", tone: "danger" };
                paint();
                return;
            }
            saving = true;
            var req = cfg.saveRequest(state, ids);
            opts.api(req.path, { method: req.method, body: JSON.stringify(req.body) }).then(function (resp) {
                saving = false;
                if (!resp || resp.error) {
                    (cfg.onRefusal || applyRefusal)(state, resp);
                    state.ask = null;
                    state.message = { text: (resp && resp.error && resp.error.message) || "Save failed. Nothing was saved.", tone: "danger" };
                    paint();
                    return;
                }
                state.message = { text: "Saved " + plural(ids.length, cfg.noun) + ".", tone: "success" };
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
            Array.prototype.forEach.call(scopeEl.querySelectorAll("[data-edit-undo]"), function (btn) {
                btn.addEventListener("click", function () {
                    var id = btn.getAttribute("data-edit-undo");
                    undo(state, id);
                    var input = opts.host.querySelector('[data-edit-input="' + id + '"]');
                    if (input) {
                        input.value = shownValue(state, id);
                    }
                    refreshRow(id);
                    refreshBar();
                    if (input) {
                        input.focus();
                    }
                });
            });
        }

        function bindBar(bar) {
            var saveBtn = bar.querySelector("[data-edit-save]");
            if (saveBtn) {
                saveBtn.addEventListener("click", save);
            }
            var discardBtn = bar.querySelector("[data-edit-discard]");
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
            var stay = bar.querySelector("[data-edit-stay]");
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

        function focusAfterLoad(selector) {
            load().then(function () {
                var again = opts.host.querySelector(selector);
                if (again) {
                    again.focus();
                }
            });
        }

        function bind() {
            var host = opts.host;
            Array.prototype.forEach.call(host.querySelectorAll("[data-edit-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-edit-filter");
                    var value = String(input.value || "");
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        request("filter the list", function () {
                            state.filters[key] = value;
                            state.offset = 0;
                            focusAfterLoad('[data-edit-filter="' + key + '"]');
                        }, function () {
                            var el = opts.host.querySelector('[data-edit-filter="' + key + '"]');
                            if (el) {
                                el.value = state.filters[key];
                            }
                        });
                    }, DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-edit-select]"), function (select) {
                select.addEventListener("change", function () {
                    var key = select.getAttribute("data-edit-select");
                    var value = String(select.value || "");
                    request("filter the list", function () {
                        state.filters[key] = value;
                        state.offset = 0;
                        load();
                    }, function () {
                        select.value = state.filters[key];
                    });
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-edit-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    var key = btn.getAttribute("data-edit-sort");
                    request("sort the list", function () {
                        state.desc = state.sort === key ? !state.desc : false;
                        state.sort = key;
                        state.offset = 0;
                        focusAfterLoad('[data-edit-sort="' + key + '"]');
                    });
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-edit-page]"), function (btn) {
                btn.addEventListener("click", function () {
                    var dir = btn.getAttribute("data-edit-page") === "next" ? 1 : -1;
                    request("change the page", function () {
                        paging().step(state, dir, state.total);
                        load();
                    });
                });
            });
            var size = host.querySelector("[data-edit-page-size]");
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
            Array.prototype.forEach.call(host.querySelectorAll("[data-edit-input]"), function (input) {
                var id = input.getAttribute("data-edit-input");
                input.addEventListener("input", function () {
                    setValue(state, id, input.value);
                    refreshRow(id);
                    refreshBar();
                });
                input.addEventListener("blur", function () {
                    input.value = settleValue(state, id, input.value, cfg.settle);
                    refreshRow(id);
                    refreshBar();
                });
                input.addEventListener("keydown", function (e) {
                    if (e && e.key === "Escape") {
                        undo(state, id);
                        input.value = shownValue(state, id);
                        refreshRow(id);
                        refreshBar();
                    }
                });
            });
            bindUndo(host);
            var bar = host.querySelector("[data-edit-savebar]");
            if (bar) {
                bindBar(bar);
            }
        }

        paint({ loading: true });
        load();
        return {
            reload: load,
            state: state,
            changeCount: function () { return changedIDs(state, cfg).length; }
        };
    }

    var api = {
        DEBOUNCE_MS: DEBOUNCE_MS,
        INVALID_MESSAGE: INVALID_MESSAGE,
        esc: esc,
        createState: createState,
        queryURL: queryURL,
        setRows: setRows,
        setValue: setValue,
        settleValue: settleValue,
        restoreEmpty: restoreEmpty,
        undo: undo,
        discard: discard,
        changedIDs: changedIDs,
        markInvalid: markInvalid,
        applyRefusal: applyRefusal,
        gridHTML: gridHTML,
        saveBarHTML: saveBarHTML,
        mount: mount
    };

    root.ShopandaAdminEditGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
