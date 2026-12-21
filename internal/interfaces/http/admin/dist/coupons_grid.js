// coupons_grid.js: the Coupons screen as a paged grid with row checkboxes
// and batch activate / deactivate / delete (PR-1918e2). GET /admin/coupons
// serves the page with a code filter as you type (two characters minimum),
// a Status (active / inactive) select, and a sort on uses and created
// (newest first by default). The view lives in the screen's query string
// (opts.query in, opts.onState out). Ticks stay across pages and filters
// until the action runs or is cleared. "Activate selected", "Deactivate
// selected" and "Delete selected" POST /admin/coupons/batch, all or
// nothing; deactivating and deleting ask first. Uses
// ShopandaProductGridPicker's tick helpers and ShopandaAdminPager. Loaded
// before admin.js.
(function (root) {
    "use strict";

    var SORTS = { usage_count: "Uses", created_at: "Created" };
    var ACTIVE = [["", "All"], ["true", "Active"], ["false", "Inactive"]];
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
        return { offset: 0, limit: 20, code: "", active: "", sort: "created_at", desc: true, selected: [] };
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
        var url = "/admin/coupons?offset=" + state.offset + "&limit=" + state.limit;
        if (textFilter(state.code)) {
            url += "&code=" + encodeURIComponent(textFilter(state.code));
        }
        if (state.active) {
            url += "&active=" + state.active;
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        state.code = get("code");
        if (known(ACTIVE, get("active"))) {
            state.active = get("active");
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
    // view, newest first).
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        if (state.code.trim()) {
            add("code", state.code.trim());
        }
        if (state.active) {
            add("active", state.active);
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

    function ids(rows) {
        return rows.map(function (r) { return r.id; });
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status) : esc(status);
    }

    function selectHTML(key, label, options, value) {
        var html = "<label>" + label + '<select data-coupon-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === value ? " selected" : "") + ">" + o[1] + "</option>";
        });
        return html + "</select></label>";
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-coupon-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function headHTML(state, canWrite, pageIDs) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, pageIDs);
            html += '<th scope="col"><input type="checkbox" data-coupon-page-toggle aria-label="Select all coupons on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (pageIDs.length ? "" : " disabled") + "></th>";
        }
        return html + '<th scope="col">Code</th><th scope="col">Promotion</th>' + sortHead(state, "usage_count") +
            '<th scope="col">Status</th>' + sortHead(state, "created_at") + '<th scope="col">Updated</th></tr></thead>';
    }

    // usesText is "count / limit", with ∞ for no limit (numbers only, so
    // nothing to escape).
    function usesText(c) {
        return String(c.usage_count || 0) + " / " + (c.usage_limit > 0 ? String(c.usage_limit) : "∞");
    }

    function rowHTML(state, c, view) {
        var code = esc(c.code || c.id);
        var html = "<tr>";
        if (view.canWrite) {
            html += '<td><input type="checkbox" data-coupon-row="' + esc(c.id) + '" aria-label="Select coupon ' + code + '"' +
                (state.selected.indexOf(c.id) >= 0 ? " checked" : "") + "></td>";
        }
        return html + '<td><a href="/admin/marketing/coupons/' + encodeURIComponent(c.id || "") + '" data-link><code>' + code + "</code></a></td>" +
            "<td>" + esc(c.promotion_name || c.promotion_id || "—") + "</td>" +
            "<td>" + usesText(c) + "</td>" +
            "<td>" + statusHTML(c.active ? "active" : "inactive") + "</td>" +
            "<td>" + esc(view.formatDate(c.created_at)) + "</td>" +
            "<td>" + esc(view.formatDate(c.updated_at)) + "</td></tr>";
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate}.
    function gridHTML(state, rows, total, view) {
        var cols = view.canWrite ? 7 : 6;
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Code<input type="search" data-coupon-filter="code" value="' + esc(state.code) + '" autocomplete="off"></label>' +
            selectHTML("active", "Status", ACTIVE, state.active) + "</div>";
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, ids(rows)) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">No coupons found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Coupons",
            label: "Coupon pages",
            sizes: grid().PAGE_SIZES
        });
        if (view.canWrite) {
            var n = state.selected.length;
            var off = n ? "" : " disabled";
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-coupon-count>' + n + " selected</span> " +
                '<button type="button" data-coupon-batch="activate"' + off + ">Activate selected</button> " +
                '<button type="button" class="admin-button-danger" data-coupon-batch="deactivate"' + off + ">Deactivate selected</button> " +
                '<button type="button" class="admin-button-danger" data-coupon-batch="delete"' + off + ">Delete selected</button> " +
                '<button type="button" class="secondary" data-coupon-clear' + off + ">Clear selection</button></div>";
        }
        return html;
    }

    // refusalText names the refused coupons (by code when known).
    function refusalText(body, codes) {
        var msg = (body && body.error && body.error.message) || "Coupons could not be changed. Nothing was changed.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (codes[r.coupon_id] || r.coupon_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function plural(n) {
        return n + " coupon" + (n === 1 ? "" : "s");
    }

    var DONE = { activate: "Activated ", deactivate: "Deactivated ", "delete": "Deleted " };

    function doneText(action, n) {
        return DONE[action] + plural(n) + ".";
    }

    // QUESTIONS are the confirms for deactivate and delete; activating
    // needs none.
    var QUESTIONS = {
        deactivate: { text: "? Shoppers can no longer use these codes.", label: "Deactivate" },
        "delete": { text: "? This cannot be undone. Orders keep the codes they used.", label: "Delete" }
    };

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query, onState(queryString), formatDate, confirm(message, options) →
    // Promise<boolean>, setTimeout, clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var codes = {};
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        opts.host.innerHTML = "<div data-coupon-msg></div><div data-coupon-grid></div>";
        var msgBox = opts.host.querySelector("[data-coupon-msg]");
        var gridBox = opts.host.querySelector("[data-coupon-grid]");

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
            var head = gridBox.querySelector("[data-coupon-page-toggle]");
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
                if (!data || !Array.isArray(data.coupons)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have products access." : ((body && body.error && body.error.message) || "Failed to load coupons.") });
                    return;
                }
                rows = data.coupons;
                total = Number(data.total) || 0;
                rows.forEach(function (c) { codes[c.id] = c.code || c.id; });
                // Past the end (an old link, or the last page deleted): go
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
                    paint({ error: "Failed to load coupons." });
                }
            });
        }

        function ask(action, n) {
            var q = QUESTIONS[action];
            if (!q || !opts.confirm) {
                return Promise.resolve(true);
            }
            return opts.confirm(q.label + " " + plural(n) + q.text, { confirmLabel: q.label, cancelLabel: "Cancel", danger: true });
        }

        function runBatch(action) {
            var picked = state.selected.slice();
            return ask(action, picked.length).then(function (ok) {
                if (!ok) {
                    return;
                }
                setMessage("", null);
                return opts.api("/admin/coupons/batch", { method: "POST", body: JSON.stringify({ coupon_ids: picked, action: action }) }).then(function (body) {
                    if (!body || body.error) {
                        setMessage(refusalText(body, codes), "danger");
                        return;
                    }
                    state.selected = [];
                    setMessage(doneText(action, picked.length), "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Coupons could not be changed. Nothing was changed.", "danger");
            });
        }

        function bind() {
            var input = gridBox.querySelector("[data-coupon-filter]");
            input.addEventListener("input", function () {
                state.code = String(input.value || "");
                state.offset = 0;
                if (timer) {
                    cancel(timer);
                }
                timer = later(function () {
                    timer = null;
                    load().then(function () {
                        var again = gridBox.querySelector("[data-coupon-filter]");
                        if (again) {
                            again.focus();
                        }
                    });
                }, grid().DEBOUNCE_MS);
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-coupon-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-coupon-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-coupon-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-coupon-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-coupon-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-coupon-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-coupon-page-toggle]");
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
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-coupon-batch]"), function (btn) {
                btn.addEventListener("click", function () {
                    runBatch(btn.getAttribute("data-coupon-batch"));
                });
            });
            var clear = gridBox.querySelector("[data-coupon-clear]");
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

    root.ShopandaCouponsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
