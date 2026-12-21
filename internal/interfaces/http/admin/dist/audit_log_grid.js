// audit_log_grid.js: Settings → Audit Log as a paged grid (PR-1918i,
// PR-1918i2). GET /admin/audit serves the page with a total, the admins'
// names, readable action names, the changed objects' names and links, the
// shop time zone and the retention. Filters: Action (name or code, with
// suggestions from GET /admin/audit/facets), Resource (ID or name) and
// Admin as you type (two characters minimum), a Resource type select,
// Result (all or errors only), a date range (days in the shop time zone)
// and Hide views, on by default. Sort: time (newest first by default),
// action, admin and result. Each row opens a detail row with the error,
// the request id and the stored details, with Copy as JSON.
// The view lives in the screen's query string (opts.query in,
// opts.onState out), except the admin filter, which can hold an email or
// a name (the PR-1918c2 rule). Uses ShopandaProductGridPicker's page sizes
// and debounce and ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { created_at: "Time", admin: "Admin", action: "Action", result: "Result" };
    var TEXT = ["action_search", "resource", "admin"];
    var SELECTS = ["resource_type", "result"];
    var DATES = ["from", "to"];
    var RESULTS = [["", "All"], ["error", "Errors only"]];
    var MIN_TEXT = 2;
    var COLS = 7;
    var DAY = /^\d{4}-\d{2}-\d{2}$/;
    // LINKS are the admin screens of the objects an entry can link to
    // (domain LinkedResourceTypes; the server says whether it still exists).
    var LINKS = {
        product: "/admin/products/",
        category: "/admin/categories/",
        order: "/admin/orders/",
        page: "/admin/content/pages/",
        promotion: "/admin/marketing/promotions/",
        coupon: "/admin/marketing/coupons/",
        content_block: "/admin/content/blocks/",
        "return": "/admin/sales/returns/",
        customer: "/admin/customers/",
        job: "/admin/operations/jobs/"
    };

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
        return {
            offset: 0, limit: 20, action_search: "", resource: "", admin: "", resource_type: "", result: "",
            from: "", to: "", hideViews: true, sort: "created_at", desc: true
        };
    }

    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    // filterQuery is the filters as API parameters, shared by the list and
    // the exports.
    function filterQuery(state) {
        var q = "";
        SELECTS.forEach(function (k) {
            if (state[k]) {
                q += "&" + k + "=" + encodeURIComponent(state[k]);
            }
        });
        TEXT.forEach(function (k) {
            if (textFilter(state[k])) {
                q += "&" + k + "=" + encodeURIComponent(textFilter(state[k]));
            }
        });
        DATES.forEach(function (k) {
            if (state[k]) {
                q += "&" + k + "=" + state[k];
            }
        });
        if (state.hideViews) {
            q += "&exclude_reads=true";
        }
        return q;
    }

    function queryURL(state) {
        return "/admin/audit?offset=" + state.offset + "&limit=" + state.limit + filterQuery(state) +
            "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // exportURL is the export of everything the filters keep (all pages).
    function exportURL(state, format) {
        return "/admin/audit/export?format=" + format + filterQuery(state);
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    // The admin filter is never read from it; action and resource_id
    // (PR-1918i links) fill the action and resource searches.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        state.action_search = get("action_search") || get("action");
        state.resource = get("resource") || get("resource_id");
        state.resource_type = get("resource_type");
        if (get("result") === "error") {
            state.result = "error";
        }
        DATES.forEach(function (k) {
            if (DAY.test(get(k))) {
                state[k] = get(k);
            }
        });
        state.hideViews = get("views") !== "1";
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

    // stateQuery is the query string for the view ("" for the default view,
    // newest first with views hidden). The admin filter stays out.
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        SELECTS.forEach(function (k) {
            if (state[k]) {
                add(k, state[k]);
            }
        });
        ["action_search", "resource"].forEach(function (k) {
            if (state[k].trim()) {
                add(k, state[k].trim());
            }
        });
        DATES.forEach(function (k) {
            if (state[k]) {
                add(k, state[k]);
            }
        });
        if (!state.hideViews) {
            add("views", "1");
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

    // sortBy sorts by a column, newest first for time and A to Z for the
    // others; the sorted column again reverses it.
    function sortBy(state, key) {
        state.desc = state.sort === key ? !state.desc : key === "created_at";
        state.sort = key;
        state.offset = 0;
    }

    // formatTime shows an entry's time in the shop time zone ("" = the
    // browser's).
    function formatTime(value, timeZone) {
        if (!value) {
            return "";
        }
        var d = new Date(value);
        if (isNaN(d.getTime())) {
            return String(value);
        }
        var opts = { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" };
        if (timeZone) {
            opts.timeZone = timeZone;
        }
        try {
            return d.toLocaleString(undefined, opts);
        } catch (e) {
            return d.toISOString();
        }
    }

    // retentionText says how long entries are kept.
    function retentionText(days) {
        var n = Number(days);
        if (!(n > 0)) {
            return "Entries are kept until they are removed.";
        }
        return "Entries older than " + n + (n === 1 ? " day" : " days") + " are removed automatically.";
    }

    function adminHTML(entry) {
        if (entry.admin_name || entry.admin_email) {
            return esc(entry.admin_name || entry.admin_email) +
                (entry.admin_name && entry.admin_email ? '<br><span class="admin-muted">' + esc(entry.admin_email) + "</span>" : "");
        }
        return '<span class="admin-muted">' + esc(entry.admin_id || "—") + "</span>";
    }

    function actionHTML(entry) {
        if (entry.action_label) {
            return esc(entry.action_label) + '<br><code class="admin-muted">' + esc(entry.action) + "</code>";
        }
        return "<code>" + esc(entry.action) + "</code>";
    }

    // resourceHTML links an object that still exists to its screen, by
    // name when it has one.
    function resourceHTML(entry) {
        var text = (entry.resource_type || "") + (entry.resource_id ? " #" + entry.resource_id : "");
        var base = LINKS.hasOwnProperty(entry.resource_type) ? LINKS[entry.resource_type] : "";
        if (entry.resource_exists && base && entry.resource_id) {
            var link = '<a href="' + base + encodeURIComponent(entry.resource_id) + '" data-link>' + esc(entry.resource_name || text) + "</a>";
            return entry.resource_name ? link + '<br><span class="admin-muted">' + esc(text) + "</span>" : link;
        }
        return esc(text || "—");
    }

    function resultHTML(result) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(result) : esc(result);
    }

    // detailValue shows a value; objects and lists as JSON (null as null).
    function detailValue(v) {
        if (typeof v === "object") {
            return JSON.stringify(v);
        }
        return String(v);
    }

    // detailHTML is the open detail row: the error and the stored details,
    // with Copy as JSON.
    function detailHTML(entry, view) {
        var html = '<tr class="admin-audit-detail"><td colspan="' + COLS + '" id="audit-detail-' + esc(entry.id) + '">';
        if (entry.error) {
            html += '<p><strong>Error:</strong> ' + esc(entry.error) + "</p>";
        }
        var meta = entry.metadata && typeof entry.metadata === "object" ? entry.metadata : {};
        if (meta.request_id) {
            html += '<p><strong>Request ID:</strong> <code>' + esc(meta.request_id) + "</code></p>";
        }
        var keys = Object.keys(meta).filter(function (k) { return k !== "request_id"; }).sort();
        if (keys.length) {
            html += '<dl class="admin-dl">';
            keys.forEach(function (k) {
                html += "<dt>" + esc(k) + "</dt><dd>" + esc(detailValue(meta[k])) + "</dd>";
            });
            html += "</dl>";
        } else if (!entry.error && !meta.request_id) {
            html += '<p class="admin-muted">No details were recorded.</p>';
        }
        html += '<p><button type="button" class="secondary" data-audit-copy="' + esc(entry.id) + '">Copy as JSON</button> ' +
            '<span role="status" aria-live="polite">' + esc(view.copied && view.copied.id === entry.id ? view.copied.text : "") + "</span></p>";
        return html + "</td></tr>";
    }

    function rowHTML(entry, view) {
        var open = !!view.open[entry.id];
        var scope = [entry.store_id, entry.language, entry.currency].filter(Boolean).join(" / ");
        var html = "<tr><td>" + esc(view.formatTime(entry.created_at)) + "</td>" +
            "<td>" + adminHTML(entry) + "</td>" +
            "<td>" + actionHTML(entry) + "</td>" +
            "<td>" + resourceHTML(entry) + "</td>" +
            "<td>" + esc(scope || "—") + "</td>" +
            "<td>" + resultHTML(entry.result) + "</td>" +
            '<td><button type="button" class="secondary outline" data-audit-open="' + esc(entry.id) + '" aria-expanded="' + open +
            '" aria-controls="audit-detail-' + esc(entry.id) + '">' + (open ? "Hide details" : "Details") + "</button></td></tr>";
        return open ? html + detailHTML(entry, view) : html;
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-audit-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    // options lists the select values, keeping a value from the address
    // that is no longer in the log.
    function options(values, value) {
        var list = [["", "All"]];
        (Array.isArray(values) ? values : []).forEach(function (v) {
            list.push([String(v), String(v)]);
        });
        if (value && !list.some(function (o) { return o[0] === value; })) {
            list.push([value, value]);
        }
        return list;
    }

    function selectHTML(label, key, opts, value) {
        var html = "<label>" + label + '<select data-audit-select="' + key + '">';
        opts.forEach(function (o) {
            html += '<option value="' + esc(o[0]) + '"' + (o[0] === value ? " selected" : "") + ">" + esc(o[1]) + "</option>";
        });
        return html + "</select></label>";
    }

    function textHTML(label, key, value, list) {
        return "<label>" + label + '<input type="search" data-audit-filter="' + key + '" value="' + esc(value) + '" autocomplete="off"' +
            (list ? ' list="' + list + '"' : "") + "></label>";
    }

    // actionList suggests the logged actions by name (the code where
    // there is no name).
    function actionList(facets) {
        var labels = facets.action_labels || {};
        var html = '<datalist id="audit-action-list">';
        (Array.isArray(facets.actions) ? facets.actions : []).forEach(function (code) {
            var name = labels.hasOwnProperty(code) ? String(labels[code]) : "";
            html += '<option value="' + esc(name || code) + '">' + (name ? esc(code) : "") + "</option>";
        });
        return html + "</datalist>";
    }

    function dateHTML(label, key, value) {
        return "<label>" + label + '<input type="date" data-audit-date="' + key + '" value="' + esc(value) + '"></label>';
    }

    // gridHTML renders the filters, table and pager. view: {loading, error,
    // facets, open (entry id → true), copied ({id, text}), timeZone,
    // formatTime}.
    function gridHTML(state, rows, total, view) {
        var facets = view.facets || {};
        var html = '<div class="product-grid-picker-filters">' +
            textHTML("Action (name or code)", "action_search", state.action_search, "audit-action-list") + actionList(facets) +
            selectHTML("Resource type", "resource_type", options(facets.resource_types, state.resource_type), state.resource_type) +
            textHTML("Resource (ID or name)", "resource", state.resource) +
            textHTML("Admin (name or email)", "admin", state.admin) +
            selectHTML("Result", "result", RESULTS, state.result) +
            dateHTML("From", "from", state.from) +
            dateHTML("To", "to", state.to) +
            '<label><input type="checkbox" data-audit-views' + (state.hideViews ? " checked" : "") + "> Hide views</label></div>";
        if (view.timeZone) {
            html += '<p class="admin-muted">Dates and times are in the shop time zone (' + esc(view.timeZone) + ").</p>";
        }
        html += '<table class="admin-table admin-table-list"><thead><tr>' + sortHead(state, "created_at") + sortHead(state, "admin") +
            sortHead(state, "action") + '<th scope="col">Resource</th><th scope="col">Scope</th>' + sortHead(state, "result") +
            '<th scope="col" aria-label="Details"></th></tr></thead><tbody>';
        if (view.error) {
            html += '<tr><td colspan="' + COLS + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + COLS + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + COLS + '" class="admin-muted">No audit entries found.' +
                (state.hideViews ? " Views are hidden; untick Hide views to see them." : "") + "</td></tr>";
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(rows[i], view);
            }
        }
        return html + "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Entries",
            label: "Audit log pages",
            sizes: grid().PAGE_SIZES
        });
    }

    // mount renders the grid in opts.host. opts: {host, api, query,
    // onState(queryString), onMeta({retentionDays, timeZone}),
    // copy(text) → Promise, setTimeout, clearTimeout}. Returns {reload,
    // state, exportURL(format)}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var facets = null;
        var timeZone = "";
        var open = {};
        var copied = null;
        var errorText = "";
        var loading = true;
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;

        function paint() {
            opts.host.innerHTML = gridHTML(state, rows, total, {
                loading: loading,
                error: errorText,
                facets: facets,
                open: open,
                copied: copied,
                timeZone: timeZone,
                formatTime: function (v) { return formatTime(v, timeZone); }
            });
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                loading = false;
                var data = body && body.data;
                if (!data || !Array.isArray(data.entries)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    errorText = forbidden ? "Your account does not have audit log access." : ((body && body.error && body.error.message) || "Failed to load audit log.");
                    paint();
                    return;
                }
                errorText = "";
                rows = data.entries;
                total = Number(data.total) || 0;
                timeZone = typeof data.time_zone === "string" ? data.time_zone : "";
                // Past the end (an old link): go to the last page.
                var last = total > 0 ? Math.floor((total - 1) / state.limit) * state.limit : 0;
                if (!rows.length && state.offset > last) {
                    state.offset = last;
                    return load();
                }
                if (opts.onMeta) {
                    opts.onMeta({ retentionDays: Number(data.retention_days) || 0, timeZone: timeZone });
                }
                if (opts.onState) {
                    opts.onState(stateQuery(state));
                }
                paint();
            }, function () {
                if (mine === seq) {
                    loading = false;
                    rows = [];
                    total = 0;
                    errorText = "Failed to load audit log.";
                    paint();
                }
            });
        }

        // loadFacets fills the action suggestions and the Resource type
        // select once; without them the select offers All (and a value
        // from the address).
        function loadFacets() {
            return opts.api("/admin/audit/facets").then(function (body) {
                var data = body && body.data;
                if (data && Array.isArray(data.actions) && Array.isArray(data.resource_types)) {
                    facets = data;
                    paint();
                }
            }, function () {});
        }

        function reloadFrom(key) {
            state.offset = 0;
            return load().then(function () {
                var again = key && opts.host.querySelector(key);
                if (again) {
                    again.focus();
                }
            });
        }

        function bind() {
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-audit-filter]"), function (input) {
                var key = input.getAttribute("data-audit-filter");
                input.addEventListener("input", function () {
                    state[key] = String(input.value || "");
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        reloadFrom('[data-audit-filter="' + key + '"]');
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-audit-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-audit-select")] = String(sel.value || "");
                    reloadFrom();
                });
            });
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-audit-date]"), function (input) {
                input.addEventListener("change", function () {
                    var v = String(input.value || "");
                    state[input.getAttribute("data-audit-date")] = DAY.test(v) ? v : "";
                    reloadFrom();
                });
            });
            var views = opts.host.querySelector("[data-audit-views]");
            if (views) {
                views.addEventListener("change", function () {
                    state.hideViews = !!views.checked;
                    reloadFrom("[data-audit-views]");
                });
            }
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-audit-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-audit-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-audit-open]"), function (btn) {
                btn.addEventListener("click", function () {
                    var id = btn.getAttribute("data-audit-open");
                    if (open[id]) {
                        delete open[id];
                    } else {
                        open[id] = true;
                    }
                    paint();
                    var again = opts.host.querySelector('[data-audit-open="' + id + '"]');
                    if (again) {
                        again.focus();
                    }
                });
            });
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-audit-copy]"), function (btn) {
                btn.addEventListener("click", function () {
                    var id = btn.getAttribute("data-audit-copy");
                    var entry = rows.filter(function (e) { return e.id === id; })[0];
                    if (!entry) {
                        return;
                    }
                    var done = function (text) {
                        copied = { id: id, text: text };
                        paint();
                    };
                    var copy = opts.copy ? opts.copy(JSON.stringify(entry, null, 2)) : null;
                    if (!copy || typeof copy.then !== "function") {
                        done("Copying is not available here.");
                        return;
                    }
                    copy.then(function () { done("Copied."); }, function () { done("Could not copy."); });
                });
            });
            pager().bind(opts.host, function (page) {
                state.offset = (page - 1) * state.limit;
                load();
            }, function (size) {
                grid().setPageSize(state, size);
                load();
            });
        }

        paint();
        load();
        loadFacets();
        return {
            reload: load,
            state: state,
            exportURL: function (format) { return exportURL(state, format); }
        };
    }

    var api = {
        createState: createState,
        queryURL: queryURL,
        exportURL: exportURL,
        stateFromQuery: stateFromQuery,
        stateQuery: stateQuery,
        sortBy: sortBy,
        formatTime: formatTime,
        retentionText: retentionText,
        gridHTML: gridHTML,
        LINKS: LINKS,
        mount: mount
    };

    root.ShopandaAuditLogGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
