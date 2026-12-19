// transactions_grid.js: the Transactions screen as a server-paged grid
// (PR-1918d3). GET /admin/payments serves the page with order (part of the
// order id), provider reference and method filters as you type (two
// characters minimum), a status select, and a sort on date and amount
// (newest first by default). The whole view lives in the screen's query
// string (opts.query in, opts.onState out). Uses ShopandaAdminPager and
// ShopandaProductGridPicker's page sizes. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { created_at: "Date", amount: "Amount" };
    var STATUSES = [["", "All"], ["pending", "pending"], ["completed", "completed"], ["failed", "failed"], ["refunded", "refunded"]];
    // FILTERS maps a text filter to its API parameter.
    var FILTERS = { order: "order", ref: "provider_ref", method: "method" };
    var MIN_TEXT = 2;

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
        return { offset: 0, limit: 20, order: "", ref: "", method: "", status: "", sort: "created_at", desc: true };
    }

    function known(list, value) {
        return list.some(function (o) { return o[0] === value; });
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/payments?offset=" + state.offset + "&limit=" + state.limit;
        Object.keys(FILTERS).forEach(function (key) {
            if (textFilter(state[key])) {
                url += "&" + FILTERS[key] + "=" + encodeURIComponent(textFilter(state[key]));
            }
        });
        if (state.status) {
            url += "&status=" + encodeURIComponent(state.status);
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        Object.keys(FILTERS).forEach(function (key) {
            state[key] = get(key);
        });
        if (known(STATUSES, get("status"))) {
            state.status = get("status");
        }
        var sort = get("sort").replace(/^-/, "");
        if (SORTS[sort]) {
            state.sort = sort;
            state.desc = get("sort").charAt(0) === "-";
        }
        grid().setPageSize(state, get("size"));
        var page = Number(get("page"));
        if (page > 1 && Math.floor(page) === page) {
            state.offset = (page - 1) * state.limit;
        }
        return state;
    }

    // stateQuery is the query string for the view ("" for the default
    // view).
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        Object.keys(FILTERS).forEach(function (key) {
            if (state[key].trim()) {
                add(key, state[key].trim());
            }
        });
        if (state.status) {
            add("status", state.status);
        }
        if (state.sort !== "created_at" || !state.desc) {
            add("sort", (state.desc ? "-" : "") + state.sort);
        }
        if (state.limit !== grid().PAGE_SIZES[0]) {
            add("size", state.limit);
        }
        if (state.offset > 0) {
            add("page", Math.floor(state.offset / state.limit) + 1);
        }
        return q.length ? "?" + q.join("&") : "";
    }

    // sortBy sorts by a column; the sorted column again reverses it.
    function sortBy(state, key) {
        state.desc = state.sort === key ? !state.desc : false;
        state.sort = key;
        state.offset = 0;
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status || "unknown") : esc(status);
    }

    function shortRef(id) {
        return "#" + String(id || "").split("-")[0].slice(0, 8);
    }

    function selectHTML(key, label, options, value) {
        var html = "<label>" + label + '<select data-tx-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === value ? " selected" : "") + ">" + o[1] + "</option>";
        });
        return html + "</select></label>";
    }

    function sortHead(state, key, cls) {
        var active = state.sort === key;
        return '<th scope="col"' + (cls ? ' class="' + cls + '"' : "") + ' aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-tx-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function rowHTML(p, view) {
        var order = "/admin/orders/" + encodeURIComponent(p.order_id || "");
        return "<tr>" +
            '<td title="' + esc(p.id) + '"><code class="admin-ref">' + esc(shortRef(p.id)) + "</code></td>" +
            '<td title="' + esc(p.order_id) + '"><a href="' + order + '" data-link><code class="admin-ref">' + esc(shortRef(p.order_id)) + "</code></a></td>" +
            "<td>" + esc(p.method) + "</td>" +
            "<td>" + statusHTML(p.status) + "</td>" +
            '<td class="num">' + esc(view.formatMoney(Number(p.amount) || 0, p.currency)) + "</td>" +
            "<td>" + (p.provider_ref ? "<code>" + esc(p.provider_ref) + "</code>" : '<span class="admin-muted">—</span>') + "</td>" +
            "<td>" + esc(view.formatDate(p.created_at)) + "</td>" +
            '<td><a href="' + order + '" data-link>View order</a></td></tr>';
    }

    // gridHTML renders filters, table and pager. view: {loading, error,
    // formatMoney, formatDate}.
    function gridHTML(state, rows, total, view) {
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Order<input type="search" data-tx-filter="order" value="' + esc(state.order) + '" autocomplete="off"></label>' +
            '<label>Provider ref<input type="search" data-tx-filter="ref" value="' + esc(state.ref) + '" autocomplete="off"></label>' +
            '<label>Method<input type="search" data-tx-filter="method" value="' + esc(state.method) + '" autocomplete="off"></label>' +
            selectHTML("status", "Status", STATUSES, state.status) + "</div>";
        html += '<table class="admin-table admin-table-list"><thead><tr><th scope="col">ID</th><th scope="col">Order</th><th scope="col">Method</th>' +
            '<th scope="col">Status</th>' + sortHead(state, "amount", "num") + '<th scope="col">Provider ref</th>' + sortHead(state, "created_at") +
            '<th scope="col">Action</th></tr></thead><tbody>';
        if (view.error) {
            html += '<tr><td colspan="8" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="8">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="8" class="admin-muted">No transactions found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(rows[i], view);
            }
        }
        return html + "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Transactions",
            label: "Transaction pages",
            sizes: grid().PAGE_SIZES
        });
    }

    // mount renders the screen in opts.host. opts: {host, api, query,
    // onState(queryString), formatMoney, formatDate, setTimeout,
    // clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var host = opts.host;

        function paint(extra) {
            var view = { formatMoney: opts.formatMoney, formatDate: opts.formatDate };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            host.innerHTML = gridHTML(state, rows, total, view);
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && body.data;
                if (!data || !Array.isArray(data.payments)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have orders access." : ((body && body.error && body.error.message) || "Failed to load transactions.") });
                    return;
                }
                rows = data.payments;
                total = Number(data.total) || 0;
                // Past the end (an old link): go to the last page.
                var last = total > 0 ? Math.floor((total - 1) / state.limit) * state.limit : 0;
                if (!rows.length && state.offset > last) {
                    state.offset = last;
                    return load();
                }
                if (opts.onState) {
                    opts.onState(stateQuery(state));
                }
                paint();
            }, function () {
                if (mine === seq) {
                    paint({ error: "Failed to load transactions." });
                }
            });
        }

        function bind() {
            Array.prototype.forEach.call(host.querySelectorAll("[data-tx-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-tx-filter");
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = host.querySelector('[data-tx-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-tx-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-tx-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-tx-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-tx-sort"));
                    load();
                });
            });
            pager().bind(host, function (page) {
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
        sortBy: sortBy,
        gridHTML: gridHTML,
        mount: mount
    };

    root.ShopandaTransactionsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
