// jobs_grid.js: Operations → Jobs as a paged grid with batch retry
// (PR-1918g). GET /admin/jobs serves the page with a job id filter as you
// type (two characters minimum), Type and Status selects, and a sort on
// every column (newest first by default). There is no total (counting the
// queue is expensive): the answer says has_more, and the pager shows
// First / Previous / Next. The Type select lists GET /admin/jobs/types.
// The view lives in the screen's query string (opts.query in, opts.onState
// out). Failed jobs get a tick; ticks stay across pages and filters until
// the retry runs or is cleared. "Retry selected" POSTs /admin/jobs/batch,
// all or nothing (a job that is no longer failed refuses the batch, named
// in the message). Rows keep their own Retry / Cancel. Uses
// ShopandaProductGridPicker's tick helpers and ShopandaAdminPager. Loaded
// before admin.js.
(function (root) {
    "use strict";

    var SORTS = { id: "ID", type: "Type", status: "Status", attempts: "Attempts", run_at: "Run at", created_at: "Created" };
    var TEXT = ["id"];
    var STATUSES = [["", "All"], ["pending", "Pending"], ["processing", "Processing"], ["done", "Done"], ["failed", "Failed"], ["cancelled", "Cancelled"]];
    var MIN_TEXT = 2;
    var MAX_TYPE = 200;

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
        return { offset: 0, limit: 20, id: "", type: "", status: "", sort: "created_at", desc: true, selected: [] };
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/jobs?offset=" + state.offset + "&limit=" + state.limit;
        TEXT.forEach(function (k) {
            if (textFilter(state[k])) {
                url += "&" + k + "=" + encodeURIComponent(textFilter(state[k]));
            }
        });
        if (state.type) {
            url += "&type=" + encodeURIComponent(state.type);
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
        var type = get("type").trim();
        if (type.length <= MAX_TYPE) {
            state.type = type;
        }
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
    // view, newest first).
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        TEXT.forEach(function (k) {
            if (state[k].trim()) {
                add(k, state[k].trim());
            }
        });
        if (state.type) {
            add("type", state.type);
        }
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

    // retryable is the ids of the failed jobs on the page (only those can
    // be ticked).
    function retryable(rows) {
        return rows.filter(function (j) { return j.status === "failed"; }).map(function (j) { return j.id; });
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status) : esc(status);
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-job-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function headHTML(state, canWrite, pageIDs) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, pageIDs);
            html += '<th scope="col"><input type="checkbox" data-job-toggle aria-label="Select all failed jobs on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (pageIDs.length ? "" : " disabled") + "></th>";
        }
        return html + sortHead(state, "id") + sortHead(state, "type") + sortHead(state, "status") + sortHead(state, "attempts") +
            sortHead(state, "run_at") + sortHead(state, "created_at") + '<th scope="col">Action</th></tr></thead>';
    }

    function rowHTML(state, j, view) {
        var id = esc(j.id);
        var html = "<tr>";
        if (view.canWrite) {
            html += "<td>" + (j.status === "failed" ?
                '<input type="checkbox" data-job-row="' + id + '" aria-label="Select job ' + id + '"' +
                (state.selected.indexOf(j.id) >= 0 ? " checked" : "") + ">" : "") + "</td>";
        }
        var action = "";
        if (view.canWrite && j.status === "failed") {
            action = '<button type="button" class="chip" data-job-action="retry" data-job-id="' + id + '">Retry</button>';
        } else if (view.canWrite && j.status === "pending") {
            action = '<button type="button" class="chip" data-job-action="cancel" data-job-id="' + id + '">Cancel</button>';
        }
        return html + '<td><a href="/admin/operations/jobs/' + encodeURIComponent(j.id || "") + '" data-link>' + id + "</a></td>" +
            "<td>" + esc(j.type) + "</td>" +
            "<td>" + statusHTML(j.status) + "</td>" +
            "<td>" + esc(String(j.attempts != null ? j.attempts : 0)) + (j.max_retries != null ? " / " + esc(String(j.max_retries)) : "") + "</td>" +
            "<td>" + esc(view.formatDate(j.run_at)) + "</td>" +
            "<td>" + esc(view.formatDate(j.created_at)) + "</td>" +
            "<td>" + action + "</td></tr>";
    }

    function selectHTML(label, key, options, value) {
        var html = "<label>" + label + '<select data-job-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + esc(o[0]) + '"' + (o[0] === value ? " selected" : "") + ">" + esc(o[1]) + "</option>";
        });
        return html + "</select></label>";
    }

    // typeOptions is All, then the known types; a type from the address
    // that is not among them stays selectable.
    function typeOptions(types, current) {
        var list = (types || []).slice();
        if (current && list.indexOf(current) < 0) {
            list.unshift(current);
        }
        return [["", "All"]].concat(list.map(function (t) { return [t, t]; }));
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, hasNext, types, formatDate}.
    function gridHTML(state, rows, view) {
        var cols = view.canWrite ? 8 : 7;
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Job ID<input type="search" data-job-filter="id" value="' + esc(state.id) + '" autocomplete="off"></label>' +
            selectHTML("Type", "type", typeOptions(view.types, state.type), state.type) +
            selectHTML("Status", "status", STATUSES, state.status) + "</div>";
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, retryable(rows)) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">' + (state.offset > 0 ? "No jobs on this page." : "No jobs found.") + "</td></tr>";
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            hasNext: !!view.hasNext,
            noun: "Jobs",
            label: "Jobs pages",
            sizes: grid().PAGE_SIZES
        });
        if (view.canWrite) {
            var n = state.selected.length;
            var off = n ? "" : " disabled";
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-job-count>' + n + " selected</span> " +
                '<button type="button" data-job-retry' + off + ">Retry selected</button> " +
                '<button type="button" class="secondary" data-job-clear' + off + ">Clear selection</button></div>";
        }
        return html;
    }

    // refusalText names the jobs a batch refused.
    function refusalText(body) {
        var msg = (body && body.error && body.error.message) || "Jobs could not be retried.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) { return r.job_id + ": " + r.message; }).join("; ") + ".";
    }

    function doneText(n) {
        return "Retried " + n + " job" + (n === 1 ? "" : "s") + ".";
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query, onState(queryString), formatDate, setTimeout, clearTimeout}.
    // Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var hasNext = false;
        var types = [];
        var loading = true;
        var errorText = "";
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        opts.host.innerHTML = "<div data-job-msg></div><div data-job-grid></div>";
        var msgBox = opts.host.querySelector("[data-job-msg]");
        var gridBox = opts.host.querySelector("[data-job-grid]");

        function setMessage(text, tone) {
            var fb = root.ShopandaAdminFeedback;
            msgBox.innerHTML = !text ? "" : (fb && fb.adminAlertHTML ? fb.adminAlertHTML(text, tone) : "<p>" + esc(text) + "</p>");
        }

        // paint renders the current page; loading and errorText carry over,
        // so the Type list arriving first does not hide them.
        function paint() {
            var view = { canWrite: canWrite, hasNext: hasNext, types: types, formatDate: opts.formatDate, loading: loading, error: errorText };
            gridBox.innerHTML = gridHTML(state, rows, view);
            var head = gridBox.querySelector("[data-job-toggle]");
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
                loading = false;
                if (!data || !Array.isArray(data.jobs)) {
                    rows = [];
                    hasNext = false;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    errorText = forbidden ? "Your account does not have jobs access." : ((body && body.error && body.error.message) || "Failed to load jobs.");
                    paint();
                    return;
                }
                errorText = "";
                rows = data.jobs;
                hasNext = data.has_more === true;
                if (opts.onState) {
                    opts.onState(stateQuery(state));
                }
                paint();
            }, function () {
                if (mine === seq) {
                    rows = [];
                    hasNext = false;
                    errorText = "Failed to load jobs.";
                    paint();
                }
            });
        }

        // loadTypes fills the Type select once; without it the select
        // offers All (and a type from the address).
        function loadTypes() {
            return opts.api("/admin/jobs/types").then(function (body) {
                var list = body && body.data && body.data.types;
                if (Array.isArray(list)) {
                    types = list;
                    paint();
                }
            }, function () {});
        }

        function runRetry() {
            var picked = state.selected.slice();
            setMessage("", null);
            return opts.api("/admin/jobs/batch", { method: "POST", body: JSON.stringify({ job_ids: picked, action: "retry" }) }).then(function (body) {
                if (!body || body.error) {
                    setMessage(refusalText(body), "danger");
                    return;
                }
                state.selected = [];
                setMessage(doneText(picked.length), "success");
                return load();
            }).catch(function () {
                setMessage("Jobs could not be retried. Nothing was changed.", "danger");
            });
        }

        function runRowAction(btn) {
            var id = btn.getAttribute("data-job-id");
            var action = btn.getAttribute("data-job-action");
            btn.disabled = true;
            setMessage("", null);
            return opts.api("/admin/jobs/" + encodeURIComponent(id) + "/" + action, { method: "POST" }).then(function (body) {
                if (!body || body.error) {
                    setMessage((body && body.error && body.error.message) || (action === "retry" ? "Retry failed." : "Cancel failed."), "danger");
                    btn.disabled = false;
                    return;
                }
                // Done with it: a retried or cancelled job leaves the
                // selection.
                grid().toggle(state, id, false);
                return load();
            }).catch(function () {
                setMessage(action === "retry" ? "Retry failed." : "Cancel failed.", "danger");
                btn.disabled = false;
            });
        }

        function bind() {
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-job-filter]"), function (input) {
                var key = input.getAttribute("data-job-filter");
                input.addEventListener("input", function () {
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = gridBox.querySelector('[data-job-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-job-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-job-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-job-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-job-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-job-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-job-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-job-toggle]");
            if (head) {
                head.addEventListener("change", function () {
                    grid().togglePage(state, retryable(rows), head.checked);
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
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-job-action]"), function (btn) {
                btn.addEventListener("click", function () {
                    runRowAction(btn);
                });
            });
            var retry = gridBox.querySelector("[data-job-retry]");
            if (retry) {
                retry.addEventListener("click", function () {
                    runRetry();
                });
            }
            var clear = gridBox.querySelector("[data-job-clear]");
            if (clear) {
                clear.addEventListener("click", function () {
                    state.selected = [];
                    paint();
                });
            }
        }

        paint();
        load();
        loadTypes();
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

    root.ShopandaJobsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
