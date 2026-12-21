// back_in_stock_admin_ui.js — Customers → Back-in-stock sign-ups as a
// paged grid (PR-2114, PR-1918c2). GET /admin/back-in-stock serves the page
// with email, customer (linked account's name) and product (name or SKU)
// filters as you type (two characters minimum), a status select and a sort
// on signed up (newest first by default). Status, product, sort and page
// live in the screen's query string (opts.query in, opts.onState out); the
// email and customer filters do not, so a searched address never lands in
// the browser history or server logs. Ticks stay across pages and filters:
// "Export selected" POSTs their ids to /admin/back-in-stock/export, and
// "Unsubscribe selected" (customers.write, asks first) POSTs them to
// /admin/back-in-stock/unsubscribe, all or nothing. "Export CSV" exports
// every sign-up the filters match. Uses ShopandaProductGridPicker's tick
// helpers and ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var STATUSES = [["", "All statuses"], ["pending", "pending"], ["confirmed", "confirmed"], ["notified", "notified"], ["unsubscribed", "unsubscribed"]];
    var MIN_TEXT = 2;

    function esc(s) {
        return String(s == null ? "" : s)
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
        return { offset: 0, limit: 20, email: "", customer: "", product: "", status: "", oldest: false, selected: [] };
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    // filterQuery is the filter part shared by the list and the export.
    function filterQuery(state) {
        var parts = [];
        ["email", "customer", "product"].forEach(function (key) {
            if (textFilter(state[key])) {
                parts.push(key + "=" + encodeURIComponent(textFilter(state[key])));
            }
        });
        if (state.status) {
            parts.push("status=" + encodeURIComponent(state.status));
        }
        if (state.oldest) {
            parts.push("sort=created_at");
        }
        return parts.join("&");
    }

    function listURL(state) {
        var q = filterQuery(state);
        return "/admin/back-in-stock?offset=" + state.offset + "&limit=" + state.limit + (q ? "&" + q : "");
    }

    function exportURL(state) {
        var q = filterQuery(state);
        return "/admin/back-in-stock/export" + (q ? "?" + q : "");
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        state.product = get("product");
        if (STATUSES.some(function (s) { return s[0] && s[0] === get("status"); })) {
            state.status = get("status");
        }
        state.oldest = get("sort") === "created_at";
        grid().setPageSize(state, get("size"));
        var page = Number(get("page"));
        if (page > 1 && Math.floor(page) === page) {
            state.offset = (page - 1) * state.limit;
        }
        return state;
    }

    // stateQuery is the query string for the view ("" for the default
    // view). It never holds the email or customer filter.
    function stateQuery(state) {
        var q = [];
        if (state.product.trim()) {
            q.push("product=" + encodeURIComponent(state.product.trim()));
        }
        if (state.status) {
            q.push("status=" + encodeURIComponent(state.status));
        }
        if (state.oldest) {
            q.push("sort=created_at");
        }
        if (state.limit !== grid().PAGE_SIZES[0]) {
            q.push("size=" + state.limit);
        }
        if (state.offset > 0) {
            q.push("page=" + (Math.floor(state.offset / state.limit) + 1));
        }
        return q.length ? "?" + q.join("&") : "";
    }

    function lastStep(row, fmt) {
        var at = { confirmed: row.confirmed_at, notified: row.notified_at, unsubscribed: row.unsubscribed_at }[row.status];
        return esc(row.status) + (at ? " " + esc(fmt(at)) : "");
    }

    function rowIDs(rows) {
        return rows.map(function (r) { return r.id; });
    }

    function headHTML(state, ids) {
        var head = grid().pageSelection(state, ids);
        return "<thead><tr>" +
            '<th scope="col"><input type="checkbox" data-bis-page-toggle aria-label="Select all sign-ups on this page"' +
            (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (ids.length ? "" : " disabled") + "></th>" +
            '<th scope="col" aria-sort="' + (state.oldest ? "ascending" : "descending") + '">' +
            '<button type="button" class="admin-sort-button" data-bis-sort>Signed up' + root.ShopandaAdminIcons.sortMark(!state.oldest) + "</button></th>" +
            '<th scope="col">Email</th><th scope="col">Product</th><th scope="col">Status</th></tr></thead>';
    }

    function rowHTML(state, r, fmt) {
        var account = r.customer_id
            ? ' <a href="/admin/customers/' + encodeURIComponent(r.customer_id) + '" data-link>' + esc(r.customer_name || "account") + "</a>"
            : "";
        return '<tr><td><input type="checkbox" data-bis-row="' + esc(r.id) + '" aria-label="Select sign-up ' + esc(r.email) + '"' +
            (state.selected.indexOf(r.id) >= 0 ? " checked" : "") + "></td>" +
            "<td>" + esc(fmt(r.created_at)) + "</td>" +
            "<td>" + esc(r.email) + account + "</td>" +
            '<td><a href="/admin/products/' + encodeURIComponent(r.product_id || "") + '" data-link>' + esc(r.product_name || r.product_id) + "</a>" +
            (r.product_slug ? " <code>" + esc(r.product_slug) + "</code>" : "") + "</td>" +
            "<td>" + lastStep(r, fmt) + "</td></tr>";
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate}.
    function gridHTML(state, rows, total, view) {
        var fmt = view.formatDate || String;
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Email<input type="search" data-bis-filter="email" value="' + esc(state.email) + '" autocomplete="off"></label>' +
            '<label>Customer<input type="search" data-bis-filter="customer" value="' + esc(state.customer) + '" autocomplete="off"></label>' +
            '<label>Product or SKU<input type="search" data-bis-filter="product" value="' + esc(state.product) + '" autocomplete="off"></label>' +
            '<label>Status<select data-bis-status>';
        STATUSES.forEach(function (s) {
            html += '<option value="' + s[0] + '"' + (s[0] === state.status ? " selected" : "") + ">" + s[1] + "</option>";
        });
        html += "</select></label> " + '<button type="button" class="secondary" data-bis-export>Export CSV</button></div>';
        html += '<table class="admin-table admin-table-list">' + headHTML(state, rowIDs(rows)) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="5" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="5">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="5" class="empty-state">No sign-ups match.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], fmt);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Sign-ups",
            label: "Sign-up pages",
            sizes: grid().PAGE_SIZES
        });
        var n = state.selected.length;
        html += '<div class="product-grid-picker-actions">' +
            '<span role="status" aria-live="polite" data-bis-count>' + n + " selected</span> " +
            '<button type="button" data-bis-export-selected' + (n ? "" : " disabled") + ">Export selected</button> ";
        if (view.canWrite) {
            html += '<button type="button" class="admin-button-danger" data-bis-unsubscribe' + (n ? "" : " disabled") + ">Unsubscribe selected</button> ";
        }
        return html + '<button type="button" class="secondary" data-bis-clear' + (n ? "" : " disabled") + ">Clear selection</button></div>";
    }

    // refusalText names the refused sign-ups (by email when known).
    function refusalText(body, known) {
        var msg = (body && body.error && body.error.message) || "Sign-ups could not be unsubscribed. Nothing was changed.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (known[r.signup_id] || r.signup_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function plural(n) {
        return n + " sign-up" + (n === 1 ? "" : "s");
    }

    // mount renders the screen in opts.host. opts: {host, api, download(path,
    // options) → Promise, canWrite, query, onState(queryString), formatDate,
    // confirm(message, options) → Promise<boolean>, setTimeout,
    // clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var known = {};
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        opts.host.innerHTML = '<div data-bis-msg></div><div data-bis-grid></div>';
        var msgBox = opts.host.querySelector("[data-bis-msg]");
        var gridBox = opts.host.querySelector("[data-bis-grid]");

        function setMessage(text, tone) {
            var fb = root.ShopandaAdminFeedback;
            msgBox.innerHTML = !text ? "" : (fb && fb.adminAlertHTML ? fb.adminAlertHTML(text, tone) : "<p>" + esc(text) + "</p>");
        }

        function paint(extra) {
            var view = { canWrite: canWrite, formatDate: opts.formatDate };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            gridBox.innerHTML = gridHTML(state, rows, total, view);
            var head = gridBox.querySelector("[data-bis-page-toggle]");
            if (head && head.getAttribute("data-indeterminate")) {
                head.indeterminate = true;
            }
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(listURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && !body.error ? body.data : null;
                if (!data || !Array.isArray(data.signups)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have customer access." : ((body && body.error && body.error.message) || "Failed to load sign-ups.") });
                    return;
                }
                rows = data.signups;
                total = Number(data.total) || 0;
                rows.forEach(function (r) { known[r.id] = r.email || r.id; });
                // Past the end (an old link, or the last page emptied): go
                // to the last page.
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
                    paint({ error: "Failed to load sign-ups." });
                }
            });
        }

        function exportSelected() {
            setMessage("", null);
            return opts.download("/admin/back-in-stock/export", { method: "POST", body: JSON.stringify({ signup_ids: state.selected.slice() }) }).catch(function (err) {
                setMessage((err && err.message) || "Export failed.", "danger");
            });
        }

        function exportAll() {
            setMessage("", null);
            return opts.download(exportURL(state)).catch(function (err) {
                setMessage((err && err.message) || "Export failed.", "danger");
            });
        }

        function unsubscribe() {
            var ids = state.selected.slice();
            var ask = opts.confirm
                ? opts.confirm("Unsubscribe " + plural(ids.length) + "? They will not get the back-in-stock email.", { confirmLabel: "Unsubscribe", cancelLabel: "Cancel", danger: true })
                : Promise.resolve(true);
            return ask.then(function (ok) {
                if (!ok) {
                    return;
                }
                setMessage("", null);
                return opts.api("/admin/back-in-stock/unsubscribe", { method: "POST", body: JSON.stringify({ signup_ids: ids }) }).then(function (body) {
                    if (!body || body.error || !body.data) {
                        setMessage(refusalText(body, known), "danger");
                        return;
                    }
                    state.selected = [];
                    setMessage("Unsubscribed " + plural(ids.length) + ".", "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Sign-ups could not be unsubscribed. Nothing was changed.", "danger");
            });
        }

        function bind() {
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-bis-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-bis-filter");
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = gridBox.querySelector('[data-bis-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            var status = gridBox.querySelector("[data-bis-status]");
            status.addEventListener("change", function () {
                state.status = String(status.value || "");
                state.offset = 0;
                load();
            });
            gridBox.querySelector("[data-bis-sort]").addEventListener("click", function () {
                state.oldest = !state.oldest;
                state.offset = 0;
                load();
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-bis-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-bis-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-bis-page-toggle]");
            head.addEventListener("change", function () {
                grid().togglePage(state, rowIDs(rows), head.checked);
                paint();
            });
            pager().bind(gridBox, function (page) {
                state.offset = (page - 1) * state.limit;
                load();
            }, function (size) {
                grid().setPageSize(state, size);
                load();
            });
            gridBox.querySelector("[data-bis-export]").addEventListener("click", exportAll);
            gridBox.querySelector("[data-bis-export-selected]").addEventListener("click", exportSelected);
            var unsub = gridBox.querySelector("[data-bis-unsubscribe]");
            if (unsub) {
                unsub.addEventListener("click", unsubscribe);
            }
            gridBox.querySelector("[data-bis-clear]").addEventListener("click", function () {
                state.selected = [];
                paint();
            });
        }

        paint({ loading: true });
        load();
        return { reload: load, state: state };
    }

    var api = {
        createState: createState,
        listURL: listURL,
        exportURL: exportURL,
        stateFromQuery: stateFromQuery,
        stateQuery: stateQuery,
        gridHTML: gridHTML,
        refusalText: refusalText,
        mount: mount
    };

    root.ShopandaBackInStockAdminUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
