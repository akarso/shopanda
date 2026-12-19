// vouchers_grid.js: the Vouchers screen as a server-paged grid
// (PR-1918e3). GET /admin/vouchers serves the page with code (dashes and
// case do not matter, so a whole code finds it) and buyer email filters as
// you type (two characters minimum), a status select, and a sort on
// redemptions left and issued (newest first by default). Status, sort and
// page live in the screen's query string (opts.query in, opts.onState out);
// the code and email filters do not, so a searched code (it is redeemable)
// or address never lands in the browser history or server logs. Each row
// keeps the register actions (PDF, redeem, unredeem, resend email), bound by
// opts.bindActions. Uses ShopandaAdminPager and ShopandaProductGridPicker's
// page sizes. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { balance: "Left", issued_at: "Issued" };
    var STATUSES = [["", "All"], ["issued", "Issued"], ["partially_redeemed", "Partially redeemed"], ["redeemed", "Redeemed"], ["void", "Void"]];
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
        return { offset: 0, limit: 20, code: "", email: "", status: "", sort: "issued_at", desc: true };
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/vouchers?offset=" + state.offset + "&limit=" + state.limit;
        if (textFilter(state.code)) {
            url += "&code=" + encodeURIComponent(textFilter(state.code));
        }
        if (textFilter(state.email)) {
            url += "&email=" + encodeURIComponent(textFilter(state.email));
        }
        if (state.status) {
            url += "&status=" + state.status;
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        if (STATUSES.some(function (o) { return o[0] === get("status"); })) {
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
    // view). It never holds the code or email filter.
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        if (state.status) {
            add("status", state.status);
        }
        if (state.sort !== "issued_at" || !state.desc) {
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
        return st ? st.statusBadge(status) : esc(status);
    }

    function shortRef(id) {
        return "#" + String(id || "").split("-")[0].slice(0, 8);
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-voucher-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    // left is the redemptions left; a void voucher has none.
    function left(v) {
        return v.status === "void" ? 0 : (v.max_redemptions || 0) - (v.redeemed_count || 0);
    }

    // actionsHTML are the register's row actions; admin.js binds them.
    function actionsHTML(v, canWrite) {
        var id = esc(v.id);
        var html = '<button type="button" data-download-voucher-pdf="' + id + '">PDF</button>';
        if (canWrite) {
            if (v.status !== "redeemed" && v.status !== "void") {
                html += ' <button type="button" data-redeem-voucher="' + id + '">Redeem</button>';
            }
            if (v.redeemed_count > 0 && v.status !== "void") {
                html += ' <button type="button" data-unredeem-voucher="' + id + '">Unredeem</button>';
            }
            html += ' <button type="button" data-resend-order-vouchers-email="' + esc(v.order_id) + '">Resend email</button>';
        }
        return html;
    }

    function rowHTML(v, view) {
        return '<tr data-voucher-id="' + esc(v.id) + '"><td><code>' + esc(v.code) + "</code></td>" +
            "<td>" + statusHTML(v.status) + "</td>" +
            "<td>" + (v.redeemed_count || 0) + " / " + (v.max_redemptions || 0) + "</td>" +
            "<td>" + left(v) + "</td>" +
            "<td>" + (v.email ? esc(v.email) : '<span class="admin-muted">—</span>') + "</td>" +
            '<td title="' + esc(v.order_id) + '"><a href="/admin/orders/' + encodeURIComponent(v.order_id || "") + '" data-link><code class="admin-ref">' + esc(shortRef(v.order_id)) + "</code></a></td>" +
            "<td>" + esc(view.formatDate(v.issued_at)) + "</td>" +
            "<td>" + actionsHTML(v, view.canWrite) + "</td></tr>";
    }

    // gridHTML renders filters, table and pager. view: {canWrite, loading,
    // error, formatDate}.
    function gridHTML(state, rows, total, view) {
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Code<input type="search" data-voucher-filter="code" value="' + esc(state.code) + '" autocomplete="off" placeholder="XXXX-XXXX-XXXX"></label>' +
            '<label>Buyer email<input type="search" data-voucher-filter="email" value="' + esc(state.email) + '" autocomplete="off"></label>' +
            '<label>Status<select data-voucher-select="status">';
        STATUSES.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === state.status ? " selected" : "") + ">" + o[1] + "</option>";
        });
        html += "</select></label></div>";
        html += '<table class="admin-table admin-table-list"><thead><tr><th scope="col">Code</th><th scope="col">Status</th><th scope="col">Used</th>' +
            sortHead(state, "balance") + '<th scope="col">Buyer</th><th scope="col">Order</th>' + sortHead(state, "issued_at") +
            '<th scope="col">Actions</th></tr></thead><tbody>';
        if (view.error) {
            html += '<tr><td colspan="8" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="8">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="8" class="admin-muted">No vouchers found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(rows[i], view);
            }
        }
        return html + "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Vouchers",
            label: "Voucher pages",
            sizes: grid().PAGE_SIZES
        });
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query, onState(queryString), formatDate, bindActions(element,
    // reload), setTimeout, clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        var box = opts.host;

        function paint(extra) {
            var view = { canWrite: canWrite, formatDate: opts.formatDate };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            box.innerHTML = gridHTML(state, rows, total, view);
            bind();
            if (opts.bindActions) {
                opts.bindActions(box, load);
            }
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && body.data;
                if (!data || !Array.isArray(data.vouchers)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have voucher access." : ((body && body.error && body.error.message) || "Failed to load vouchers.") });
                    return;
                }
                rows = data.vouchers;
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
                    paint({ error: "Failed to load vouchers." });
                }
            });
        }

        function bind() {
            Array.prototype.forEach.call(box.querySelectorAll("[data-voucher-filter]"), function (input) {
                var key = input.getAttribute("data-voucher-filter");
                input.addEventListener("input", function () {
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = box.querySelector('[data-voucher-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            var sel = box.querySelector("[data-voucher-select]");
            sel.addEventListener("change", function () {
                state.status = String(sel.value || "");
                state.offset = 0;
                load();
            });
            Array.prototype.forEach.call(box.querySelectorAll("[data-voucher-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-voucher-sort"));
                    load();
                });
            });
            pager().bind(box, function (page) {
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

    root.ShopandaVouchersGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
