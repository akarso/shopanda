// promotions_grid.js: the Promotions screen as a paged grid with row
// checkboxes and batch activate / deactivate (PR-1918e). GET
// /admin/promotions serves the page with a name filter as you type (two
// characters minimum), Status (active / inactive) and When (current /
// scheduled / expired) selects, and a sort on name, starts and ends
// (newest first by default). The view lives in the screen's query string
// (opts.query in, opts.onState out). Ticks stay across pages and filters
// until the action runs or is cleared. "Activate selected" / "Deactivate
// selected" POST /admin/promotions/batch, all or nothing; deactivating asks
// first. Uses ShopandaProductGridPicker's tick helpers and
// ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { name: "Name", start_at: "Starts", end_at: "Ends" };
    var ACTIVE = [["", "All"], ["true", "Active"], ["false", "Inactive"]];
    var WINDOWS = [["", "Any time"], ["current", "Current"], ["scheduled", "Scheduled"], ["expired", "Expired"]];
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
        return { offset: 0, limit: 20, name: "", active: "", window: "", sort: "created_at", desc: true, selected: [] };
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
        var url = "/admin/promotions?offset=" + state.offset + "&limit=" + state.limit;
        if (textFilter(state.name)) {
            url += "&name=" + encodeURIComponent(textFilter(state.name));
        }
        if (state.active) {
            url += "&active=" + state.active;
        }
        if (state.window) {
            url += "&window=" + state.window;
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        state.name = get("name");
        if (known(ACTIVE, get("active"))) {
            state.active = get("active");
        }
        if (known(WINDOWS, get("when"))) {
            state.window = get("when");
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
        if (state.name.trim()) {
            add("name", state.name.trim());
        }
        if (state.active) {
            add("active", state.active);
        }
        if (state.window) {
            add("when", state.window);
        }
        if (state.sort !== "created_at") {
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

    function ids(rows) {
        return rows.map(function (r) { return r.id; });
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status) : esc(status);
    }

    function selectHTML(key, label, options, value) {
        var html = "<label>" + label + '<select data-promo-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === value ? " selected" : "") + ">" + o[1] + "</option>";
        });
        return html + "</select></label>";
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-promo-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function headHTML(state, canWrite, pageIDs) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, pageIDs);
            html += '<th scope="col"><input type="checkbox" data-promo-page-toggle aria-label="Select all promotions on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (pageIDs.length ? "" : " disabled") + "></th>";
        }
        return html + sortHead(state, "name") + '<th scope="col">Type</th><th scope="col">Discount</th><th scope="col">Status</th>' +
            sortHead(state, "start_at") + sortHead(state, "end_at") + '<th scope="col">Updated</th></tr></thead>';
    }

    // dateHTML is a start or end date, or a muted word when there is none.
    function dateHTML(value, none, view) {
        return value ? esc(view.formatDate(value)) : '<span class="admin-muted">' + none + "</span>";
    }

    function rowHTML(state, p, view) {
        var name = esc(p.name || p.id);
        var html = "<tr>";
        if (view.canWrite) {
            html += '<td><input type="checkbox" data-promo-row="' + esc(p.id) + '" aria-label="Select promotion ' + name + '"' +
                (state.selected.indexOf(p.id) >= 0 ? " checked" : "") + "></td>";
        }
        return html + '<td><a href="/admin/marketing/promotions/' + encodeURIComponent(p.id || "") + '" data-link>' + name + "</a></td>" +
            "<td>" + esc(p.type) + "</td>" +
            "<td>" + view.discount(p) + "</td>" +
            "<td>" + statusHTML(p.active ? "active" : "inactive") + "</td>" +
            "<td>" + dateHTML(p.start_at, "Now", view) + "</td>" +
            "<td>" + dateHTML(p.end_at, "Never", view) + "</td>" +
            "<td>" + esc(view.formatDate(p.updated_at)) + "</td></tr>";
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate, discount(promotion) → HTML}.
    function gridHTML(state, rows, total, view) {
        var cols = view.canWrite ? 8 : 7;
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Name<input type="search" data-promo-filter="name" value="' + esc(state.name) + '" autocomplete="off"></label>' +
            selectHTML("active", "Status", ACTIVE, state.active) + selectHTML("window", "When", WINDOWS, state.window) + "</div>";
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, ids(rows)) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">No promotions found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Promotions",
            label: "Promotion pages",
            sizes: grid().PAGE_SIZES
        });
        if (view.canWrite) {
            var n = state.selected.length;
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-promo-count>' + n + " selected</span> " +
                '<button type="button" data-promo-batch="activate"' + (n ? "" : " disabled") + ">Activate selected</button> " +
                '<button type="button" class="admin-button-danger" data-promo-batch="deactivate"' + (n ? "" : " disabled") + ">Deactivate selected</button> " +
                '<button type="button" class="secondary" data-promo-clear' + (n ? "" : " disabled") + ">Clear selection</button></div>";
        }
        return html;
    }

    // refusalText names the refused promotions (by name when known).
    function refusalText(body, names) {
        var msg = (body && body.error && body.error.message) || "Promotions could not be changed. Nothing was changed.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (names[r.promotion_id] || r.promotion_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function plural(n) {
        return n + " promotion" + (n === 1 ? "" : "s");
    }

    function doneText(action, n) {
        return (action === "activate" ? "Activated " : "Deactivated ") + plural(n) + ".";
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query, onState(queryString), formatDate, discount(promotion) → HTML,
    // confirm(message, options) → Promise<boolean>, setTimeout,
    // clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var names = {};
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        opts.host.innerHTML = "<div data-promo-msg></div><div data-promo-grid></div>";
        var msgBox = opts.host.querySelector("[data-promo-msg]");
        var gridBox = opts.host.querySelector("[data-promo-grid]");

        function setMessage(text, tone) {
            var fb = root.ShopandaAdminFeedback;
            msgBox.innerHTML = !text ? "" : (fb && fb.adminAlertHTML ? fb.adminAlertHTML(text, tone) : "<p>" + esc(text) + "</p>");
        }

        function paint(extra) {
            var view = { canWrite: canWrite, formatDate: opts.formatDate, discount: opts.discount };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            gridBox.innerHTML = gridHTML(state, rows, total, view);
            var head = gridBox.querySelector("[data-promo-page-toggle]");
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
                var data = body && body.data;
                if (!data || !Array.isArray(data.promotions)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have products access." : ((body && body.error && body.error.message) || "Failed to load promotions.") });
                    return;
                }
                rows = data.promotions;
                total = Number(data.total) || 0;
                rows.forEach(function (p) { names[p.id] = p.name || p.id; });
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
                    paint({ error: "Failed to load promotions." });
                }
            });
        }

        // ask confirms a deactivate; activating needs no confirmation.
        function ask(action, n) {
            if (action !== "deactivate" || !opts.confirm) {
                return Promise.resolve(true);
            }
            return opts.confirm("Deactivate " + plural(n) + "? Their discounts stop applying at once.", { confirmLabel: "Deactivate", cancelLabel: "Cancel", danger: true });
        }

        function runBatch(action) {
            var picked = state.selected.slice();
            return ask(action, picked.length).then(function (ok) {
                if (!ok) {
                    return;
                }
                setMessage("", null);
                return opts.api("/admin/promotions/batch", { method: "POST", body: JSON.stringify({ promotion_ids: picked, action: action }) }).then(function (body) {
                    if (!body || body.error) {
                        setMessage(refusalText(body, names), "danger");
                        return;
                    }
                    state.selected = [];
                    setMessage(doneText(action, picked.length), "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Promotions could not be changed. Nothing was changed.", "danger");
            });
        }

        function bind() {
            var input = gridBox.querySelector("[data-promo-filter]");
            input.addEventListener("input", function () {
                state.name = String(input.value || "");
                state.offset = 0;
                if (timer) {
                    cancel(timer);
                }
                timer = later(function () {
                    timer = null;
                    load().then(function () {
                        var again = gridBox.querySelector("[data-promo-filter]");
                        if (again) {
                            again.focus();
                        }
                    });
                }, grid().DEBOUNCE_MS);
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-promo-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-promo-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-promo-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-promo-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-promo-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-promo-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-promo-page-toggle]");
            if (head) {
                head.addEventListener("change", function () {
                    grid().togglePage(state, ids(rows), head.checked);
                    paint();
                });
            }
            pager().bind(gridBox, function (page) {
                state.offset = (page - 1) * state.limit;
                load();
            }, function (size) {
                grid().setPageSize(state, size);
                load();
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-promo-batch]"), function (btn) {
                btn.addEventListener("click", function () {
                    runBatch(btn.getAttribute("data-promo-batch"));
                });
            });
            var clear = gridBox.querySelector("[data-promo-clear]");
            if (clear) {
                clear.addEventListener("click", function () {
                    state.selected = [];
                    paint();
                });
            }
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
        refusalText: refusalText,
        doneText: doneText,
        mount: mount
    };

    root.ShopandaPromotionsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
