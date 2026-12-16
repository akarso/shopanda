// product_grid_picker.js: a paged, filtered product grid with a checkbox
// per row and one action on the ticked rows (PR-1918). Filters and paging
// run on the server (GET /admin/products with sku, name, category filters
// and include_total), so it works on any catalogue size. Ticks are kept
// across pages and filter changes until the action runs or is cleared.
// Loaded before admin.js; uses ShopandaProductListPaging.skuCellHTML.
// opts.marked(id) names products already chosen elsewhere (PR-1947): such
// a row shows the label and cannot be ticked.
(function (root) {
    "use strict";

    var PAGE_SIZES = [20, 50, 100];
    var DEBOUNCE_MS = 300;
    var ACTION_CONCURRENCY = 5;

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // createState is one grid's paging, filters and ticks. base holds the
    // fixed filters (category_id or not_in_category_id).
    function createState(base) {
        return { offset: 0, limit: PAGE_SIZES[0], sku: "", name: "", base: base || {}, selected: [] };
    }

    // queryURL is the list request for the state's page.
    function queryURL(state) {
        var url = "/admin/products?offset=" + state.offset + "&limit=" + state.limit + "&include_total=1";
        var keys = Object.keys(state.base || {}).sort();
        for (var i = 0; i < keys.length; i++) {
            if (state.base[keys[i]]) {
                url += "&" + keys[i] + "=" + encodeURIComponent(state.base[keys[i]]);
            }
        }
        if (state.sku.trim()) {
            url += "&sku=" + encodeURIComponent(state.sku.trim());
        }
        if (state.name.trim()) {
            url += "&name=" + encodeURIComponent(state.name.trim());
        }
        return url;
    }

    // setFilter changes one column filter and returns to the first page.
    function setFilter(state, key, value) {
        if (key !== "sku" && key !== "name") {
            return;
        }
        state[key] = String(value || "");
        state.offset = 0;
    }

    // setPageSize keeps a known size and returns to the first page.
    function setPageSize(state, size) {
        var n = Number(size);
        if (PAGE_SIZES.indexOf(n) < 0) {
            return;
        }
        state.limit = n;
        state.offset = 0;
    }

    function pageInfo(state, total) {
        var count = Math.max(0, Number(total) || 0);
        var pages = Math.max(1, Math.ceil(count / state.limit));
        var page = Math.floor(state.offset / state.limit) + 1;
        return { page: page, pages: pages, total: count, hasPrev: state.offset > 0, hasNext: state.offset + state.limit < count };
    }

    // step moves one page back (-1) or forward (+1) within the total.
    function step(state, dir, total) {
        var info = pageInfo(state, total);
        if (dir < 0 && info.hasPrev) {
            state.offset = Math.max(0, state.offset - state.limit);
        } else if (dir > 0 && info.hasNext) {
            state.offset += state.limit;
        }
    }

    function isSelected(state, id) {
        return state.selected.indexOf(id) >= 0;
    }

    function toggle(state, id, on) {
        var at = state.selected.indexOf(id);
        if (on && at < 0) {
            state.selected.push(id);
        } else if (!on && at >= 0) {
            state.selected.splice(at, 1);
        }
    }

    // togglePage ticks or unticks every row on the page (header checkbox).
    function togglePage(state, ids, on) {
        for (var i = 0; i < ids.length; i++) {
            toggle(state, ids[i], on);
        }
    }

    // pageSelection is the header checkbox state: "all", "some" or "none".
    function pageSelection(state, ids) {
        var n = 0;
        for (var i = 0; i < ids.length; i++) {
            if (isSelected(state, ids[i])) {
                n++;
            }
        }
        if (ids.length > 0 && n === ids.length) {
            return "all";
        }
        return n > 0 ? "some" : "none";
    }

    function markOf(marked, id) {
        return marked ? String(marked(id) || "") : "";
    }

    // selectableIDs is the page's ids that can be ticked (not marked).
    function selectableIDs(rows, marked) {
        var out = [];
        for (var i = 0; i < rows.length; i++) {
            if (!markOf(marked, rows[i].id)) {
                out.push(rows[i].id);
            }
        }
        return out;
    }

    // dropMarked unticks products that became marked (for example after
    // they were added).
    function dropMarked(state, marked) {
        state.selected = state.selected.filter(function (id) { return !markOf(marked, id); });
    }

    function pick(row, a, b) {
        return row[a] != null ? row[a] : row[b];
    }

    // rowsFrom reads list items (wire names ID / Name / Type / Status).
    function rowsFrom(products) {
        var out = [];
        for (var i = 0; i < (products || []).length; i++) {
            var p = products[i] || {};
            out.push({
                id: String(pick(p, "id", "ID") || ""),
                name: String(pick(p, "name", "Name") || ""),
                type: String(pick(p, "type", "Type") || ""),
                status: String(pick(p, "status", "Status") || ""),
                skus: Array.isArray(p.skus) ? p.skus : undefined,
                variantCount: p.variant_count
            });
        }
        return out;
    }

    function skuCell(row) {
        var paging = root.ShopandaProductListPaging;
        if (paging && paging.skuCellHTML) {
            return paging.skuCellHTML(row.skus, row.variantCount, "");
        }
        return "<td>" + esc(row.skus && row.skus[0] || "") + "</td>";
    }

    // gridHTML renders the filters, table, pager and action bar. opts:
    // {prefix, actionLabel, danger, emptyText, loading, error, marked}.
    function gridHTML(state, rows, total, opts) {
        var p = esc(opts.prefix);
        var info = pageInfo(state, total);
        var ids = selectableIDs(rows, opts.marked);
        var head = pageSelection(state, ids);
        var html = '<div class="product-grid-picker" data-grid="' + p + '">';
        html += '<div class="product-grid-picker-filters">' +
            '<label>SKU<input type="search" data-grid-filter="sku" value="' + esc(state.sku) + '" autocomplete="off"></label>' +
            '<label>Name<input type="search" data-grid-filter="name" value="' + esc(state.name) + '" autocomplete="off"></label>' +
            "</div>";
        html += '<table class="admin-table admin-table-list"><thead><tr>' +
            '<th scope="col"><input type="checkbox" data-grid-page-toggle aria-label="Select all products on this page"' +
            (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (ids.length ? "" : " disabled") + "></th>" +
            '<th scope="col">SKU</th><th scope="col">Name</th><th scope="col">Type</th><th scope="col">Status</th>' +
            "</tr></thead><tbody>";
        if (opts.error) {
            html += '<tr><td colspan="5" role="alert">' + esc(opts.error) + "</td></tr>";
        } else if (opts.loading) {
            html += '<tr><td colspan="5">Loading…</td></tr>';
        } else if (rows.length === 0) {
            html += '<tr><td colspan="5" class="admin-muted">' + esc(opts.emptyText || "No products.") + "</td></tr>";
        } else {
            for (var i = 0; i < rows.length; i++) {
                var r = rows[i];
                var mark = markOf(opts.marked, r.id);
                html += "<tr>" +
                    '<td><input type="checkbox" data-grid-row="' + esc(r.id) + '" aria-label="Select ' + esc(r.name || r.id) + '"' +
                    (mark ? " disabled" : (isSelected(state, r.id) ? " checked" : "")) + "></td>" +
                    skuCell(r) +
                    "<td>" + esc(r.name) +
                    (mark ? ' <span class="badge badge-muted" data-grid-marked>' + esc(mark) + "</span>" : "") +
                    "</td><td>" + esc(r.type) + "</td><td>" + esc(r.status) + "</td></tr>";
            }
        }
        html += "</tbody></table>";
        html += '<div class="product-grid-picker-pager">' +
            '<button type="button" class="secondary" data-grid-page="prev"' + (info.hasPrev ? "" : " disabled") + ">Previous</button> " +
            "<span>Page " + info.page + " of " + info.pages + " (" + info.total + " products)</span> " +
            '<button type="button" class="secondary" data-grid-page="next"' + (info.hasNext ? "" : " disabled") + ">Next</button> " +
            '<label>Per page<select data-grid-page-size>';
        for (var s = 0; s < PAGE_SIZES.length; s++) {
            html += '<option value="' + PAGE_SIZES[s] + '"' + (PAGE_SIZES[s] === state.limit ? " selected" : "") + ">" + PAGE_SIZES[s] + "</option>";
        }
        html += "</select></label></div>";
        var n = state.selected.length;
        html += '<div class="product-grid-picker-actions">' +
            '<span role="status" aria-live="polite" data-grid-count>' + n + " selected</span> " +
            '<button type="button" data-grid-action' + (opts.danger ? ' class="admin-button-danger"' : "") + (n ? "" : " disabled") + ">" +
            esc(opts.actionLabel) + "</button> " +
            '<button type="button" class="secondary" data-grid-clear' + (n ? "" : " disabled") + ">Clear selection</button>" +
            "</div></div>";
        return html;
    }

    // runAll calls fn(id) for each id, a few at a time; resolves with the
    // ids that failed.
    function runAll(ids, fn) {
        var failed = [];
        var next = 0;
        function worker() {
            if (next >= ids.length) {
                return Promise.resolve();
            }
            var id = ids[next++];
            return Promise.resolve().then(function () { return fn(id); }).then(function (ok) {
                if (ok === false) {
                    failed.push(id);
                }
            }, function () {
                failed.push(id);
            }).then(worker);
        }
        var workers = [];
        for (var i = 0; i < Math.min(ACTION_CONCURRENCY, ids.length); i++) {
            workers.push(worker());
        }
        return Promise.all(workers).then(function () { return failed; });
    }

    // mount renders a grid in opts.host and wires it. opts: {host, api,
    // base, prefix, actionLabel, danger, emptyText, marked(id) → label,
    // onAction(id) → Promise of true / false, onDone(done, failed),
    // setTimeout}. Returns {reload}.
    function mount(opts) {
        var state = createState(opts.base);
        var rows = [];
        var total = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var seq = 0;

        function paint(extra) {
            dropMarked(state, opts.marked);
            var o = { prefix: opts.prefix, actionLabel: opts.actionLabel, danger: opts.danger, emptyText: opts.emptyText, marked: opts.marked };
            if (extra) {
                o.loading = extra.loading;
                o.error = extra.error;
            }
            opts.host.innerHTML = gridHTML(state, rows, total, o);
            var head = opts.host.querySelector("[data-grid-page-toggle]");
            if (head && head.getAttribute("data-indeterminate")) {
                head.indeterminate = true;
            }
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && !body.error ? body.data : null;
                if (!data || !Array.isArray(data.products)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have products access." : ((body && body.error && body.error.message) || "Products could not be loaded.") });
                    return;
                }
                rows = rowsFrom(data.products);
                total = Number(data.total) || 0;
                if (rows.length === 0 && state.offset > 0) {
                    state.offset = Math.max(0, state.offset - state.limit);
                    return load();
                }
                paint();
            }, function () {
                if (mine === seq) {
                    paint({ error: "Products could not be loaded." });
                }
            });
        }

        function bind() {
            var host = opts.host;
            Array.prototype.forEach.call(host.querySelectorAll("[data-grid-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-grid-filter");
                    setFilter(state, key, input.value);
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = opts.host.querySelector('[data-grid-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-grid-row]"), function (box) {
                box.addEventListener("change", function () {
                    toggle(state, box.getAttribute("data-grid-row"), box.checked);
                    paint();
                });
            });
            var head = host.querySelector("[data-grid-page-toggle]");
            if (head) {
                head.addEventListener("change", function () {
                    togglePage(state, rows.map(function (r) { return r.id; }), head.checked);
                    paint();
                });
            }
            Array.prototype.forEach.call(host.querySelectorAll("[data-grid-page]"), function (btn) {
                btn.addEventListener("click", function () {
                    step(state, btn.getAttribute("data-grid-page") === "next" ? 1 : -1, total);
                    load();
                });
            });
            var size = host.querySelector("[data-grid-page-size]");
            if (size) {
                size.addEventListener("change", function () {
                    setPageSize(state, size.value);
                    load();
                });
            }
            var clear = host.querySelector("[data-grid-clear]");
            if (clear) {
                clear.addEventListener("click", function () {
                    state.selected = [];
                    paint();
                });
            }
            var action = host.querySelector("[data-grid-action]");
            if (action) {
                action.addEventListener("click", function () {
                    var ids = state.selected.slice();
                    if (!ids.length) {
                        return;
                    }
                    action.disabled = true;
                    runAll(ids, opts.onAction).then(function (failed) {
                        state.selected = failed.slice();
                        if (opts.onDone) {
                            opts.onDone(ids.length - failed.length, failed.length);
                        }
                    });
                });
            }
        }

        paint({ loading: true });
        load();
        return { reload: load, state: state };
    }

    var api = {
        PAGE_SIZES: PAGE_SIZES,
        DEBOUNCE_MS: DEBOUNCE_MS,
        createState: createState,
        queryURL: queryURL,
        setFilter: setFilter,
        setPageSize: setPageSize,
        pageInfo: pageInfo,
        step: step,
        toggle: toggle,
        togglePage: togglePage,
        pageSelection: pageSelection,
        rowsFrom: rowsFrom,
        selectableIDs: selectableIDs,
        gridHTML: gridHTML,
        runAll: runAll,
        mount: mount
    };

    root.ShopandaProductGridPicker = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
