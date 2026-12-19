// returns_grid.js: the Returns screen as a server-paged grid (PR-1918d2).
// GET /admin/returns serves the page with order (part of the order id) and
// customer (contact or account email) filters as you type (two characters
// minimum), a status select, and a sort on the date (newest first by
// default). Order, status, sort and page live in the screen's query string
// (opts.query in, opts.onState out); the customer filter does not, so a
// searched address never lands in the browser history or server logs.
// Uses ShopandaAdminPager and ShopandaProductGridPicker's page sizes.
// Loaded before admin.js.
(function (root) {
    "use strict";

    var STATUSES = [["", "All"], ["requested", "requested"], ["approved", "approved"], ["received", "received"], ["refunded", "refunded"], ["rejected", "rejected"], ["cancelled", "cancelled"]];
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
        return { offset: 0, limit: 20, order: "", customer: "", status: "", desc: true };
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
        var url = "/admin/returns?offset=" + state.offset + "&limit=" + state.limit;
        ["order", "customer"].forEach(function (key) {
            if (textFilter(state[key])) {
                url += "&" + key + "=" + encodeURIComponent(textFilter(state[key]));
            }
        });
        if (state.status) {
            url += "&status=" + encodeURIComponent(state.status);
        }
        return url + "&sort=" + (state.desc ? "-" : "") + "created_at";
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        state.order = get("order");
        if (known(STATUSES, get("status"))) {
            state.status = get("status");
        }
        if (get("sort") === "created_at") {
            state.desc = false;
        }
        grid().setPageSize(state, get("size"));
        var page = Number(get("page"));
        if (page > 1 && Math.floor(page) === page) {
            state.offset = (page - 1) * state.limit;
        }
        return state;
    }

    // stateQuery is the query string for the view ("" for the default
    // view). It never holds the customer filter.
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        if (state.order.trim()) {
            add("order", state.order.trim());
        }
        if (state.status) {
            add("status", state.status);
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

    // toggleSort reverses the date order.
    function toggleSort(state) {
        state.desc = !state.desc;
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
        var html = "<label>" + label + '<select data-ret-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === value ? " selected" : "") + ">" + o[1] + "</option>";
        });
        return html + "</select></label>";
    }

    function sortHead(state) {
        return '<th scope="col" aria-sort="' + (state.desc ? "descending" : "ascending") + '">' +
            '<button type="button" class="admin-sort-button" data-ret-sort>Date' + root.ShopandaAdminIcons.sortMark(state.desc) + "</button></th>";
    }

    // customerHTML is the customer's email, linked to the account; a guest
    // shows Guest and the order's contact email.
    function customerHTML(r) {
        var email = r.customer_email || "";
        if (!r.customer_id) {
            return '<td><span class="admin-muted">Guest</span>' + (email ? "<div>" + esc(email) + "</div>" : "") + "</td>";
        }
        return '<td><a href="/admin/customers/' + encodeURIComponent(r.customer_id) + '" data-link>' + esc(email || shortRef(r.customer_id)) + "</a></td>";
    }

    function refHTML(id, href) {
        return '<td title="' + esc(id) + '"><a href="' + href + '" data-link><code class="admin-ref">' + esc(shortRef(id)) + "</code></a></td>";
    }

    function rowHTML(r, view) {
        var href = "/admin/sales/returns/" + encodeURIComponent(r.id || "");
        return "<tr>" + refHTML(r.id, href) +
            refHTML(r.order_id, "/admin/orders/" + encodeURIComponent(r.order_id || "")) +
            customerHTML(r) +
            "<td>" + statusHTML(r.status) + "</td>" +
            '<td class="num">' + esc(view.formatMoney(Number(r.total_amount) || 0, r.currency)) + "</td>" +
            "<td>" + esc(view.formatDate(r.created_at)) + "</td>" +
            '<td><a href="' + href + '" data-link>View</a></td></tr>';
    }

    // gridHTML renders filters, table and pager. view: {loading, error,
    // formatMoney, formatDate}.
    function gridHTML(state, rows, total, view) {
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Order<input type="search" data-ret-filter="order" value="' + esc(state.order) + '" autocomplete="off"></label>' +
            '<label>Customer email<input type="search" data-ret-filter="customer" value="' + esc(state.customer) + '" autocomplete="off"></label>' +
            selectHTML("status", "Status", STATUSES, state.status) + "</div>";
        html += '<table class="admin-table admin-table-list"><thead><tr><th scope="col">ID</th><th scope="col">Order</th><th scope="col">Customer</th>' +
            '<th scope="col">Status</th><th scope="col" class="num">Total</th>' + sortHead(state) +
            '<th scope="col">Action</th></tr></thead><tbody>';
        if (view.error) {
            html += '<tr><td colspan="7" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="7">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="7" class="admin-muted">No returns found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(rows[i], view);
            }
        }
        return html + "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Returns",
            label: "Return pages",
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
                if (!data || !Array.isArray(data.returns)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have orders access." : ((body && body.error && body.error.message) || "Failed to load returns.") });
                    return;
                }
                rows = data.returns;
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
                    paint({ error: "Failed to load returns." });
                }
            });
        }

        function bind() {
            Array.prototype.forEach.call(host.querySelectorAll("[data-ret-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-ret-filter");
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = host.querySelector('[data-ret-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(host.querySelectorAll("[data-ret-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-ret-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            host.querySelector("[data-ret-sort]").addEventListener("click", function () {
                toggleSort(state);
                load();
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
        toggleSort: toggleSort,
        gridHTML: gridHTML,
        mount: mount
    };

    root.ShopandaReturnsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
