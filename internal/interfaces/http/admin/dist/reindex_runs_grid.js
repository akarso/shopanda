// reindex_runs_grid.js: the run history of Operations → Search as a paged
// grid (PR-1918g2). GET /admin/search/reindex serves the page with a run
// id filter as you type (two characters minimum), Scope and Status
// selects, a sort on started, finished and status (newest first by
// default) and a total. The view lives in the screen's query string
// (opts.query in, opts.onState out). Read-only: the trigger form above it
// stays in admin.js, which calls reload() when a run ends. Uses
// ShopandaProductGridPicker's page sizes and debounce and
// ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { status: "Status", started_at: "Started", finished_at: "Finished" };
    var TEXT = ["id"];
    var SCOPES = [["", "All"], ["all", "Whole catalog"], ["products", "Some products"]];
    var STATUSES = [["", "All"], ["processing", "Processing"], ["completed", "Completed"], ["failed", "Failed"]];
    var REQUESTED = { products: "products", categories: "categories", since: "changed since" };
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
        return { offset: 0, limit: 20, id: "", scope: "", status: "", sort: "started_at", desc: true };
    }

    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function known(options, value) {
        return options.some(function (o) { return o[0] === value; });
    }

    function queryURL(state) {
        var url = "/admin/search/reindex?offset=" + state.offset + "&limit=" + state.limit;
        TEXT.forEach(function (k) {
            if (textFilter(state[k])) {
                url += "&" + k + "=" + encodeURIComponent(textFilter(state[k]));
            }
        });
        if (state.scope) {
            url += "&scope=" + state.scope;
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
        TEXT.forEach(function (k) { state[k] = get(k); });
        if (known(SCOPES, get("scope"))) {
            state.scope = get("scope");
        }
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
    // view, newest first).
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        TEXT.forEach(function (k) {
            if (state[k].trim()) {
                add(k, state[k].trim());
            }
        });
        if (state.scope) {
            add("scope", state.scope);
        }
        if (state.status) {
            add("status", state.status);
        }
        if (state.sort !== "started_at" || !state.desc) {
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

    // scopeLabel names what the run indexed and, when it differs, what was
    // asked for (a large partial request runs as the whole catalog).
    function scopeLabel(run) {
        var label = run.scope === "all" ? "Whole catalog" : (run.scope === "products" ? "Some products" : String(run.scope || "—"));
        var asked = run.scope_params && REQUESTED[run.scope_params.requested_scope];
        return asked ? label + " (asked: " + asked + ")" : label;
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status) : esc(status);
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-run-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function count(n) {
        return esc(String(n != null ? n : 0));
    }

    function rowHTML(run, view) {
        return "<tr><td><code>" + esc(run.id) + "</code></td>" +
            "<td>" + esc(scopeLabel(run)) + "</td>" +
            "<td>" + statusHTML(run.status) + (run.status === "failed" && run.last_error ? '<br><span class="admin-muted">' + esc(run.last_error) + "</span>" : "") + "</td>" +
            "<td>" + count(run.processed_count) + " / " + count(run.total_count) + "</td>" +
            "<td>" + esc(view.formatDate(run.started_at)) + "</td>" +
            "<td>" + esc(view.formatDate(run.finished_at)) + "</td></tr>";
    }

    function selectHTML(label, key, options, value) {
        var html = "<label>" + label + '<select data-run-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === value ? " selected" : "") + ">" + o[1] + "</option>";
        });
        return html + "</select></label>";
    }

    // gridHTML renders filters, table and pager. view: {loading, error,
    // formatDate}.
    function gridHTML(state, rows, total, view) {
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Run ID<input type="search" data-run-filter="id" value="' + esc(state.id) + '" autocomplete="off"></label>' +
            selectHTML("Scope", "scope", SCOPES, state.scope) +
            selectHTML("Status", "status", STATUSES, state.status) + "</div>";
        html += '<table class="admin-table admin-table-list"><thead><tr><th scope="col">ID</th><th scope="col">Scope</th>' +
            sortHead(state, "status") + '<th scope="col">Progress</th>' + sortHead(state, "started_at") + sortHead(state, "finished_at") +
            "</tr></thead><tbody>";
        if (view.error) {
            html += '<tr><td colspan="6" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="6">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="6" class="admin-muted">No reindex runs found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(rows[i], view);
            }
        }
        return html + "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Runs",
            label: "Reindex run pages",
            sizes: grid().PAGE_SIZES
        });
    }

    // mount renders the history in opts.host. opts: {host, api, query,
    // onState(queryString), formatDate, setTimeout, clearTimeout}. Returns
    // {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;

        function paint(extra) {
            var view = { formatDate: opts.formatDate };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            opts.host.innerHTML = gridHTML(state, rows, total, view);
            bind();
        }

        function load() {
            var mine = ++seq;
            return opts.api(queryURL(state)).then(function (body) {
                if (mine !== seq) {
                    return;
                }
                var data = body && body.data;
                if (!data || !Array.isArray(data.runs)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have search reindex access." : ((body && body.error && body.error.message) || "Failed to load run history.") });
                    return;
                }
                rows = data.runs;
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
                    rows = [];
                    total = 0;
                    paint({ error: "Failed to load run history." });
                }
            });
        }

        function bind() {
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-run-filter]"), function (input) {
                var key = input.getAttribute("data-run-filter");
                input.addEventListener("input", function () {
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = opts.host.querySelector('[data-run-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-run-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-run-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-run-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-run-sort"));
                    load();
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
        scopeLabel: scopeLabel,
        gridHTML: gridHTML,
        mount: mount
    };

    root.ShopandaReindexRunsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
