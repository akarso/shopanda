// pages_grid.js: the Pages screen as a paged grid with row checkboxes and
// batch publish / unpublish (PR-1918f). GET /admin/pages serves the page
// with title and slug filters as you type (two characters minimum), a
// Status (published / draft) select, and a sort on title and updated (most
// recently updated first by default). The view lives in the screen's query
// string (opts.query in, opts.onState out). Ticks stay across pages and
// filters until the action runs or is cleared. "Publish selected" /
// "Unpublish selected" POST /admin/pages/batch, all or nothing;
// unpublishing asks first. Uses ShopandaProductGridPicker's tick helpers and
// ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { title: "Title", updated_at: "Updated" };
    var TEXT = ["title", "slug"];
    var ACTIVE = [["", "All"], ["true", "Published"], ["false", "Draft"]];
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
        return { offset: 0, limit: 20, title: "", slug: "", active: "", sort: "updated_at", desc: true, selected: [] };
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/pages?offset=" + state.offset + "&limit=" + state.limit;
        TEXT.forEach(function (k) {
            if (textFilter(state[k])) {
                url += "&" + k + "=" + encodeURIComponent(textFilter(state[k]));
            }
        });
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
        TEXT.forEach(function (k) { state[k] = get(k); });
        if (ACTIVE.some(function (o) { return o[0] === get("active"); })) {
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
    // view, most recently updated first).
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        TEXT.forEach(function (k) {
            if (state[k].trim()) {
                add(k, state[k].trim());
            }
        });
        if (state.active) {
            add("active", state.active);
        }
        if (state.sort !== "updated_at" || !state.desc) {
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

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-page-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function headHTML(state, canWrite, pageIDs) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, pageIDs);
            html += '<th scope="col"><input type="checkbox" data-page-toggle aria-label="Select all pages on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (pageIDs.length ? "" : " disabled") + "></th>";
        }
        return html + sortHead(state, "title") + '<th scope="col">Slug</th><th scope="col">Language</th><th scope="col">Status</th>' +
            sortHead(state, "updated_at") + "</tr></thead>";
    }

    function rowHTML(state, p, view) {
        var title = esc(p.title || p.slug || p.id);
        var html = "<tr>";
        if (view.canWrite) {
            html += '<td><input type="checkbox" data-page-row="' + esc(p.id) + '" aria-label="Select page ' + title + '"' +
                (state.selected.indexOf(p.id) >= 0 ? " checked" : "") + "></td>";
        }
        return html + '<td><a href="/admin/content/pages/' + encodeURIComponent(p.id || "") + '" data-link>' + title + "</a></td>" +
            "<td>" + esc(p.slug) + "</td>" +
            "<td>" + esc(p.language || "—") + "</td>" +
            "<td>" + statusHTML(p.is_active ? "active" : "draft") + "</td>" +
            "<td>" + esc(view.formatDate(p.updated_at)) + "</td></tr>";
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate}.
    function gridHTML(state, rows, total, view) {
        var cols = view.canWrite ? 6 : 5;
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Title<input type="search" data-page-filter="title" value="' + esc(state.title) + '" autocomplete="off"></label>' +
            '<label>Slug<input type="search" data-page-filter="slug" value="' + esc(state.slug) + '" autocomplete="off"></label>' +
            '<label>Status<select data-page-select="active">';
        ACTIVE.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === state.active ? " selected" : "") + ">" + o[1] + "</option>";
        });
        html += "</select></label></div>";
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, ids(rows)) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">No pages found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Pages",
            label: "Page list pages",
            sizes: grid().PAGE_SIZES
        });
        if (view.canWrite) {
            var n = state.selected.length;
            var off = n ? "" : " disabled";
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-page-count>' + n + " selected</span> " +
                '<button type="button" data-page-batch="publish"' + off + ">Publish selected</button> " +
                '<button type="button" class="admin-button-danger" data-page-batch="unpublish"' + off + ">Unpublish selected</button> " +
                '<button type="button" class="secondary" data-page-clear' + off + ">Clear selection</button></div>";
        }
        return html;
    }

    // refusalText names the refused pages (by title when known).
    function refusalText(body, titles) {
        var msg = (body && body.error && body.error.message) || "Pages could not be changed. Nothing was changed.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (titles[r.page_id] || r.page_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function plural(n) {
        return n + " page" + (n === 1 ? "" : "s");
    }

    function doneText(action, n) {
        return (action === "publish" ? "Published " : "Unpublished ") + plural(n) + ".";
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query, onState(queryString), formatDate, confirm(message, options) →
    // Promise<boolean>, setTimeout, clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = opts.query ? stateFromQuery(opts.query) : createState();
        var rows = [];
        var total = 0;
        var titles = {};
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        opts.host.innerHTML = "<div data-page-msg></div><div data-page-grid></div>";
        var msgBox = opts.host.querySelector("[data-page-msg]");
        var gridBox = opts.host.querySelector("[data-page-grid]");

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
            var head = gridBox.querySelector("[data-page-toggle]");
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
                if (!data || !Array.isArray(data.pages)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have pages access." : ((body && body.error && body.error.message) || "Failed to load pages.") });
                    return;
                }
                rows = data.pages;
                total = Number(data.total) || 0;
                rows.forEach(function (p) { titles[p.id] = p.title || p.slug || p.id; });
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
                    paint({ error: "Failed to load pages." });
                }
            });
        }

        // ask confirms an unpublish; publishing needs no confirmation.
        function ask(action, n) {
            if (action !== "unpublish" || !opts.confirm) {
                return Promise.resolve(true);
            }
            return opts.confirm("Unpublish " + plural(n) + "? They go offline at once and their links stop working.", { confirmLabel: "Unpublish", cancelLabel: "Cancel", danger: true });
        }

        function runBatch(action) {
            var picked = state.selected.slice();
            return ask(action, picked.length).then(function (ok) {
                if (!ok) {
                    return;
                }
                setMessage("", null);
                return opts.api("/admin/pages/batch", { method: "POST", body: JSON.stringify({ page_ids: picked, action: action }) }).then(function (body) {
                    if (!body || body.error) {
                        setMessage(refusalText(body, titles), "danger");
                        return;
                    }
                    state.selected = [];
                    setMessage(doneText(action, picked.length), "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Pages could not be changed. Nothing was changed.", "danger");
            });
        }

        function bind() {
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-page-filter]"), function (input) {
                var key = input.getAttribute("data-page-filter");
                input.addEventListener("input", function () {
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = gridBox.querySelector('[data-page-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            var sel = gridBox.querySelector("[data-page-select]");
            sel.addEventListener("change", function () {
                state.active = String(sel.value || "");
                state.offset = 0;
                load();
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-page-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-page-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-page-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-page-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-page-toggle]");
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
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-page-batch]"), function (btn) {
                btn.addEventListener("click", function () {
                    runBatch(btn.getAttribute("data-page-batch"));
                });
            });
            var clear = gridBox.querySelector("[data-page-clear]");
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

    root.ShopandaPagesGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
