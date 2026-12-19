// idempotency_grid.js: Integrations → Inbound Idempotency as a paged grid
// (PR-1918g3). GET /admin/integrations/idempotency serves the page with a
// key filter as you type (two characters minimum, case ignored) and a sort
// on created (newest first by default). The table is never pruned, so the
// answer says has_more instead of a total and the pager shows First,
// Previous and Next. The view lives in the screen's query string
// (opts.query in, opts.onState out). Read-only: each key links to its
// record, where the stored response can be replayed. Uses
// ShopandaProductGridPicker's page sizes and debounce and
// ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var MIN_TEXT = 2;
    var COLS = 7;

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function grid() {
        return root.ShopandaProductGridPicker;
    }

    function pager() {
        return root.ShopandaAdminPager;
    }

    function createState() {
        return { offset: 0, limit: 20, key: "", desc: true };
    }

    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/integrations/idempotency?offset=" + state.offset + "&limit=" + state.limit;
        if (textFilter(state.key)) {
            url += "&key=" + encodeURIComponent(textFilter(state.key));
        }
        return url + "&sort=" + (state.desc ? "-" : "") + "created_at";
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        state.key = get("key");
        state.desc = get("sort") !== "created_at";
        grid().setPageSize(state, get("size"));
        var page = Number(get("page"));
        if (page > 1 && Math.floor(page) === page) {
            state.offset = (page - 1) * state.limit;
        }
        return state;
    }

    // stateQuery is the query string for the view ("" for the default
    // view, newest first).
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        if (state.key.trim()) {
            add("key", state.key.trim());
        }
        if (!state.desc) {
            add("sort", "created_at");
        }
        if (state.limit !== grid().PAGE_SIZES[0]) {
            add("size", state.limit);
        }
        if (state.offset > 0) {
            add("page", Math.floor(state.offset / state.limit) + 1);
        }
        return q.length ? "?" + q.join("&") : "";
    }

    // detailHref links a record; the encoded parts need no HTML escaping.
    function detailHref(record) {
        return "/admin/integrations/idempotency/" +
            encodeURIComponent(record.plugin_slug || "") + "/" +
            encodeURIComponent(record.idempotency_key || "");
    }

    function completedHTML(done) {
        var st = root.ShopandaAdminStatus;
        var status = done ? "active" : "inactive";
        var label = done ? "yes" : "no";
        return st ? st.statusBadge(status, label) : label;
    }

    function rowHTML(record, view) {
        return "<tr><td>" + esc(record.plugin_slug) + "</td>" +
            '<td><a href="' + detailHref(record) + '" data-link>' + esc(record.idempotency_key) + "</a></td>" +
            "<td>" + esc(record.method) + "</td>" +
            "<td>" + esc(record.path) + "</td>" +
            "<td>" + esc(record.status_code ? String(record.status_code) : "") + "</td>" +
            "<td>" + completedHTML(record.completed === true) + "</td>" +
            "<td>" + esc(view.formatDate(record.created_at)) + "</td></tr>";
    }

    function createdHead(state) {
        return '<th scope="col" aria-sort="' + (state.desc ? "descending" : "ascending") + '">' +
            '<button type="button" class="admin-sort-button" data-idem-sort>Created' + root.ShopandaAdminIcons.sortMark(state.desc) + "</button></th>";
    }

    // gridHTML renders the filter, table and pager. view: {loading, error,
    // hasNext, formatDate}.
    function gridHTML(state, rows, view) {
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Key<input type="search" data-idem-filter value="' + esc(state.key) + '" autocomplete="off"></label></div>';
        html += '<table class="admin-table admin-table-list"><thead><tr><th scope="col">Plugin</th><th scope="col">Key</th>' +
            '<th scope="col">Method</th><th scope="col">Path</th><th scope="col">Status</th><th scope="col">Completed</th>' +
            createdHead(state) + "</tr></thead><tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + COLS + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + COLS + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + COLS + '" class="admin-muted">' +
                (state.offset > 0 ? "No records on this page." : "No idempotency records found.") + "</td></tr>";
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(rows[i], view);
            }
        }
        return html + "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            hasNext: !!view.hasNext,
            noun: "Records",
            label: "Idempotency record pages",
            sizes: grid().PAGE_SIZES
        });
    }

    // mount renders the grid in opts.host. opts: {host, api, query,
    // onState(queryString), formatDate, setTimeout, clearTimeout}. Returns
    // {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var hasNext = false;
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;

        function paint(extra) {
            var view = { formatDate: opts.formatDate, hasNext: hasNext };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            opts.host.innerHTML = gridHTML(state, rows, view);
            bind();
        }

        // fail shows the error in place of the rows and turns Next off.
        function fail(message) {
            hasNext = false;
            paint({ error: message });
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && body.data;
                if (!data || !Array.isArray(data.records)) {
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    fail(forbidden ? "Your account does not have settings access." : ((body && body.error && body.error.message) || "Failed to load idempotency records."));
                    return;
                }
                rows = data.records;
                hasNext = data.has_more === true;
                if (opts.onState) {
                    opts.onState(stateQuery(state));
                }
                paint();
            }, function () {
                if (mine === seq) {
                    fail("Failed to load idempotency records.");
                }
            });
        }

        function bind() {
            var input = opts.host.querySelector("[data-idem-filter]");
            if (input) {
                input.addEventListener("input", function () {
                    state.key = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = opts.host.querySelector("[data-idem-filter]");
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            }
            var sort = opts.host.querySelector("[data-idem-sort]");
            if (sort) {
                sort.addEventListener("click", function () {
                    state.desc = !state.desc;
                    state.offset = 0;
                    load();
                });
            }
            pager().bind(opts.host, function (page) {
                state.offset = (page - 1) * state.limit;
                load();
            }, function (size) {
                grid().setPageSize(state, size);
                load();
            });
        }

        paint({ loading: true });
        load();
        return { reload: load, state: state };
    }

    var api = {
        createState: createState,
        queryURL: queryURL,
        stateFromQuery: stateFromQuery,
        stateQuery: stateQuery,
        detailHref: detailHref,
        gridHTML: gridHTML,
        mount: mount
    };

    root.ShopandaIdempotencyGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
