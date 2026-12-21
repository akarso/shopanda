// media_grid.js: the Media Library as a paged grid with row checkboxes and
// batch delete (PR-1918f3). GET /admin/media serves the page with a name
// filter as you type (two characters minimum), a Type select, and a sort on
// name, size and uploaded (newest first by default). The view lives in the
// screen's query string (opts.query in, opts.onState out). Ticks stay across
// pages and filters until the delete runs or is cleared. "Delete selected"
// asks, then POSTs /admin/media/batch: files in use or missing refuse the
// whole batch (named in the message); a file that fails while deleting does
// not stop the others. Rows offer Preview and Copy URL (opts.preview,
// opts.copy). Uses ShopandaProductGridPicker's tick helpers and
// ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { filename: "Name", size: "Size", created_at: "Uploaded" };
    var TEXT = ["q"];
    var TYPES = [["", "All"], ["image", "Images"], ["pdf", "PDF"], ["zip", "ZIP"]];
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
        return { offset: 0, limit: 20, q: "", type: "", sort: "created_at", desc: true, selected: [] };
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/media?offset=" + state.offset + "&limit=" + state.limit;
        TEXT.forEach(function (k) {
            if (textFilter(state[k])) {
                url += "&" + k + "=" + encodeURIComponent(textFilter(state[k]));
            }
        });
        if (state.type) {
            url += "&type=" + state.type;
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState();
        TEXT.forEach(function (k) { state[k] = get(k); });
        if (TYPES.some(function (o) { return o[0] === get("type"); })) {
            state.type = get("type");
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

    // typeLabel is a short name for a mime type.
    function typeLabel(mime) {
        var m = String(mime || "");
        if (m === "application/pdf") {
            return "PDF";
        }
        if (m === "application/zip") {
            return "ZIP";
        }
        if (m === "image/x-icon") {
            return "Icon";
        }
        if (m === "image/svg+xml") {
            return "SVG";
        }
        if (m.indexOf("image/") === 0) {
            return m.slice(6).toUpperCase();
        }
        return m || "—";
    }

    function previewHTML(a) {
        var thumbs = a.thumbnails || {};
        var src = thumbs.small || thumbs.medium || a.url;
        if (!src || String(a.mime_type || "").indexOf("image/") !== 0) {
            return '<span class="admin-muted">—</span>';
        }
        return '<img src="' + esc(src) + '" alt="" loading="lazy" width="48" height="48" style="object-fit:cover">';
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-media-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function headHTML(state, canWrite, pageIDs) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, pageIDs);
            html += '<th scope="col"><input type="checkbox" data-media-toggle aria-label="Select all files on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (pageIDs.length ? "" : " disabled") + "></th>";
        }
        return html + '<th scope="col">Preview</th>' + sortHead(state, "filename") + '<th scope="col">Type</th>' +
            sortHead(state, "size") + sortHead(state, "created_at") + '<th scope="col">Actions</th></tr></thead>';
    }

    function rowHTML(state, a, view) {
        var name = esc(a.filename || a.id);
        var id = esc(a.id);
        var html = "<tr>";
        if (view.canWrite) {
            html += '<td><input type="checkbox" data-media-row="' + id + '" aria-label="Select file ' + name + '"' +
                (state.selected.indexOf(a.id) >= 0 ? " checked" : "") + "></td>";
        }
        return html + "<td>" + previewHTML(a) + "</td>" +
            "<td>" + name + "</td>" +
            "<td>" + esc(typeLabel(a.mime_type)) + "</td>" +
            "<td>" + esc(view.formatBytes(a.size)) + "</td>" +
            "<td>" + esc(view.formatDate(a.created_at)) + "</td>" +
            '<td><button type="button" class="secondary" data-media-preview="' + id + '">Preview</button> ' +
            '<button type="button" class="secondary" data-media-copy="' + id + '">Copy URL</button></td></tr>';
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate, formatBytes}.
    function gridHTML(state, rows, total, view) {
        var cols = view.canWrite ? 7 : 6;
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Name<input type="search" data-media-filter="q" value="' + esc(state.q) + '" autocomplete="off"></label>' +
            '<label>Type<select data-media-select="type">';
        TYPES.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === state.type ? " selected" : "") + ">" + o[1] + "</option>";
        });
        html += "</select></label></div>";
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, ids(rows)) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">No files found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Files",
            label: "Media library pages",
            sizes: grid().PAGE_SIZES
        });
        if (view.canWrite) {
            var n = state.selected.length;
            var off = n ? "" : " disabled";
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-media-count>' + n + " selected</span> " +
                '<button type="button" class="admin-button-danger" data-media-delete' + off + ">Delete selected</button> " +
                '<button type="button" class="secondary" data-media-clear' + off + ">Clear selection</button></div>";
        }
        return html;
    }

    // refusalText names the files a delete refused or could not delete (by
    // name when known).
    function refusalText(body, titles) {
        var msg = (body && body.error && body.error.message) || "Files could not be deleted.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (titles[r.asset_id] || r.asset_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function plural(n) {
        return n + " file" + (n === 1 ? "" : "s");
    }

    function doneText(n) {
        return "Deleted " + plural(n) + ".";
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query, onState(queryString), formatDate, formatBytes, preview(asset),
    // copy(asset), confirm(message, options) → Promise<boolean>, setTimeout,
    // clearTimeout}. Returns {reload, state}.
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
        opts.host.innerHTML = "<div data-media-msg></div><div data-media-grid></div>";
        var msgBox = opts.host.querySelector("[data-media-msg]");
        var gridBox = opts.host.querySelector("[data-media-grid]");

        function setMessage(text, tone) {
            var fb = root.ShopandaAdminFeedback;
            msgBox.innerHTML = !text ? "" : (fb && fb.adminAlertHTML ? fb.adminAlertHTML(text, tone) : "<p>" + esc(text) + "</p>");
        }

        function paint(extra) {
            var view = { canWrite: canWrite, formatDate: opts.formatDate, formatBytes: opts.formatBytes };
            if (extra) {
                view.loading = extra.loading;
                view.error = extra.error;
            }
            gridBox.innerHTML = gridHTML(state, rows, total, view);
            var head = gridBox.querySelector("[data-media-toggle]");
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
                if (!data || !Array.isArray(data.assets)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have media access." : ((body && body.error && body.error.message) || "Failed to load media library.") });
                    return;
                }
                rows = data.assets;
                total = Number(data.total) || 0;
                rows.forEach(function (a) { titles[a.id] = a.filename || a.id; });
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
                    paint({ error: "Failed to load media library." });
                }
            });
        }

        // ask confirms the delete.
        function ask(n) {
            if (!opts.confirm) {
                return Promise.resolve(true);
            }
            return opts.confirm("Delete " + plural(n) + "? This cannot be undone. Files that are in use are not deleted.", { confirmLabel: "Delete", cancelLabel: "Cancel", danger: true });
        }

        function forget(ids) {
            state.selected = state.selected.filter(function (id) { return ids.indexOf(id) < 0; });
        }

        function runDelete() {
            var picked = state.selected.slice();
            return ask(picked.length).then(function (ok) {
                if (!ok) {
                    return;
                }
                setMessage("", null);
                return opts.api("/admin/media/batch", { method: "POST", body: JSON.stringify({ asset_ids: picked, action: "delete" }) }).then(function (body) {
                    if (!body || body.error) {
                        // Some went (a file failed while deleting): drop
                        // those from the selection and reload.
                        var gone = body && body.error && body.error.details && body.error.details.deleted_asset_ids;
                        setMessage(refusalText(body, titles), "danger");
                        if (Array.isArray(gone) && gone.length) {
                            forget(gone);
                            return load();
                        }
                        return;
                    }
                    state.selected = [];
                    setMessage(doneText(picked.length), "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Files could not be deleted.", "danger");
            });
        }

        function byID(id) {
            return rows.filter(function (a) { return a.id === id; })[0];
        }

        function bind() {
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-media-filter]"), function (input) {
                var key = input.getAttribute("data-media-filter");
                input.addEventListener("input", function () {
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = gridBox.querySelector('[data-media-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            var sel = gridBox.querySelector("[data-media-select]");
            sel.addEventListener("change", function () {
                state.type = String(sel.value || "");
                state.offset = 0;
                load();
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-media-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-media-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-media-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-media-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-media-toggle]");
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
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-media-preview]"), function (btn) {
                btn.addEventListener("click", function () {
                    var a = byID(btn.getAttribute("data-media-preview"));
                    if (a && opts.preview) {
                        opts.preview(a);
                    }
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-media-copy]"), function (btn) {
                btn.addEventListener("click", function () {
                    var a = byID(btn.getAttribute("data-media-copy"));
                    if (a && opts.copy) {
                        opts.copy(a);
                        setMessage("Copied URL for " + (a.filename || a.id) + ".", "success");
                    }
                });
            });
            var del = gridBox.querySelector("[data-media-delete]");
            if (del) {
                del.addEventListener("click", function () {
                    runDelete();
                });
            }
            var clear = gridBox.querySelector("[data-media-clear]");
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
        typeLabel: typeLabel,
        mount: mount
    };

    root.ShopandaMediaGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
