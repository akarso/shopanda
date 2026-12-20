// reviews_grid.js: the Reviews screen as a paged grid with row checkboxes
// and batch moderation (PR-1918c). GET /admin/reviews serves the page with
// product and author filters (as you type; the author filter also matches
// the email for roles that may read customers), status (pending by default)
// and rating selects, and a sort on rating and submitted (newest first by
// default). Text filters start at two characters. Filters, sort and page
// live in the screen's query string (opts.query in, opts.onState out), so
// Back, reload and a pasted link return to the same view; ?product=<id>
// (the product page's link) keeps one product. Only pending
// reviews can be ticked; ticks stay across pages and filters until the
// action runs or is cleared. "Approve selected" / "Reject selected" POST
// /admin/reviews/batch, all or nothing; rejecting asks first. Each pending
// row also has its own Approve / Reject. Uses ShopandaProductGridPicker's
// tick helpers and ShopandaAdminPager. Loaded before admin.js.
(function (root) {
    "use strict";

    var SORTS = { rating: "Rating", created_at: "Submitted" };
    var STATUSES = [["pending", "Pending"], ["approved", "Approved"], ["rejected", "Rejected"], ["", "All"]];
    var RATINGS = [["", "Any"], ["5", "5"], ["4", "4"], ["3", "3"], ["2", "2"], ["1", "1"]];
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

    function createState(productID) {
        return { offset: 0, limit: 20, productID: productID || "", product: "", author: "", status: "pending", rating: "", sort: "created_at", desc: true, selected: [] };
    }

    // textFilter is the filter text to send: trimmed, and none below
    // MIN_TEXT characters.
    function textFilter(value) {
        var v = String(value || "").trim();
        return v.length >= MIN_TEXT ? v : "";
    }

    function queryURL(state) {
        var url = "/admin/reviews?offset=" + state.offset + "&limit=" + state.limit;
        if (state.productID) {
            url += "&product_id=" + encodeURIComponent(state.productID);
        }
        ["product", "author"].forEach(function (key) {
            if (textFilter(state[key])) {
                url += "&" + key + "=" + encodeURIComponent(textFilter(state[key]));
            }
        });
        if (state.status) {
            url += "&status=" + encodeURIComponent(state.status);
        }
        if (state.rating) {
            url += "&rating=" + encodeURIComponent(state.rating);
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // stateFromQuery reads the screen's query string (anything with
    // get(name), such as URLSearchParams); unknown values keep the default.
    function stateFromQuery(query) {
        var get = function (k) { return String(query.get(k) || ""); };
        var state = createState(get("product"));
        state.product = get("product_name");
        state.author = get("author");
        var status = get("status");
        if (status === "all") {
            state.status = "";
        } else if (["pending", "approved", "rejected"].indexOf(status) >= 0) {
            state.status = status;
        }
        if (/^[1-5]$/.test(get("rating"))) {
            state.rating = get("rating");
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

    // stateQuery is the query string for the view ("" when it is the
    // default view); stateFromQuery reads it back.
    function stateQuery(state) {
        var q = [];
        var add = function (k, v) { q.push(k + "=" + encodeURIComponent(v)); };
        if (state.productID) {
            add("product", state.productID);
        }
        if (state.product.trim()) {
            add("product_name", state.product.trim());
        }
        if (state.author.trim()) {
            add("author", state.author.trim());
        }
        if (state.status !== "pending") {
            add("status", state.status || "all");
        }
        if (state.rating) {
            add("rating", state.rating);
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

    function isPending(row) {
        return String(row.status || "").toLowerCase() === "pending";
    }

    function selectableIDs(rows) {
        return rows.filter(isPending).map(function (r) { return r.id; });
    }

    function stars(rating) {
        return Math.max(0, Math.min(5, Number(rating) || 0)) + "/5";
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status || "unknown") : esc(status);
    }

    function selectHTML(key, label, options, value) {
        var html = "<label>" + label + '<select data-rev-select="' + key + '">';
        options.forEach(function (o) {
            html += '<option value="' + o[0] + '"' + (o[0] === value ? " selected" : "") + ">" + o[1] + "</option>";
        });
        return html + "</select></label>";
    }

    function sortHead(state, key) {
        var active = state.sort === key;
        return '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
            '<button type="button" class="admin-sort-button" data-rev-sort="' + key + '">' + SORTS[key] +
            (active ? root.ShopandaAdminIcons.sortMark(state.desc) : "") + "</button></th>";
    }

    function headHTML(state, canWrite, ids) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, ids);
            html += '<th scope="col"><input type="checkbox" data-rev-page-toggle aria-label="Select all pending reviews on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (ids.length ? "" : " disabled") + "></th>";
        }
        html += sortHead(state, "rating") + '<th scope="col">Review</th><th scope="col">Product</th><th scope="col">Author</th><th scope="col">Status</th>' +
            sortHead(state, "created_at");
        if (canWrite) {
            html += '<th scope="col">Actions</th>';
        }
        return html + "</tr></thead>";
    }

    function rowHTML(state, row, view) {
        var label = esc(row.title || row.id || "Review");
        var pending = isPending(row);
        var html = "<tr>";
        if (view.canWrite) {
            html += '<td><input type="checkbox" data-rev-row="' + esc(row.id) + '" aria-label="Select review ' + label + '"' +
                (pending ? (state.selected.indexOf(row.id) >= 0 ? " checked" : "") : " disabled") + "></td>";
        }
        html += "<td>" + esc(stars(row.rating)) + "</td>" +
            "<td><strong>" + label + "</strong>" + (row.body ? '<p class="settings-scope-note">' + esc(row.body) + "</p>" : "") + "</td>" +
            '<td><a href="/admin/products/' + encodeURIComponent(row.product_id || "") + '" data-link>' + esc(row.product_name || row.product_id) + "</a></td>" +
            "<td>" + esc(row.author_name || row.customer_id || "—") +
            (row.author_email ? '<div class="admin-muted">' + esc(row.author_email) + "</div>" : "") + "</td>" +
            "<td>" + statusHTML(row.status) + "</td>" +
            "<td>" + esc(view.formatDate ? view.formatDate(row.created_at) : String(row.created_at || "").substring(0, 10)) + "</td>";
        if (view.canWrite) {
            html += "<td>";
            if (pending) {
                html += '<button type="button" class="review-approve-btn" data-rev-one="approve" data-review-id="' + esc(row.id) + '" aria-label="Approve review ' + label + '">Approve</button> ' +
                    '<button type="button" class="review-reject-btn" data-rev-one="reject" data-review-id="' + esc(row.id) + '" aria-label="Reject review ' + label + '">Reject</button>';
            } else if (String(row.status || "").toLowerCase() === "approved") {
                html += '<span class="settings-scope-note">Visible on storefront</span>';
            } else {
                html += '<span class="settings-scope-note">Hidden from storefront</span>';
            }
            html += "</td>";
        }
        return html + "</tr>";
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate}.
    function gridHTML(state, rows, total, view) {
        var cols = view.canWrite ? 8 : 6;
        var ids = selectableIDs(rows);
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Product<input type="search" data-rev-filter="product" value="' + esc(state.product) + '" autocomplete="off"></label>' +
            '<label>Author<input type="search" data-rev-filter="author" value="' + esc(state.author) + '" autocomplete="off"></label>' +
            selectHTML("status", "Status", STATUSES, state.status) + selectHTML("rating", "Rating", RATINGS, state.rating) + "</div>";
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, ids) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">No reviews found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        html += "</tbody></table>" + pager().pagerHTML({
            page: Math.floor(state.offset / state.limit) + 1,
            size: state.limit,
            total: total,
            noun: "Reviews",
            label: "Review pages",
            sizes: grid().PAGE_SIZES
        });
        if (view.canWrite) {
            var n = state.selected.length;
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-rev-count>' + n + " selected</span> " +
                '<button type="button" data-rev-batch="approve"' + (n ? "" : " disabled") + ">Approve selected</button> " +
                '<button type="button" data-rev-batch="reject"' + (n ? "" : " disabled") + ">Reject selected</button> " +
                '<button type="button" class="secondary" data-rev-clear' + (n ? "" : " disabled") + ">Clear selection</button></div>";
        }
        return html;
    }

    // refusalText names the refused reviews (by title when known).
    function refusalText(body, known) {
        var msg = (body && body.error && body.error.message) || "Reviews could not be moderated. Nothing was changed.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (known[r.review_id] || r.review_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function plural(n) {
        return n + " review" + (n === 1 ? "" : "s");
    }

    function doneText(action, n) {
        return (action === "approve" ? "Approved " : "Rejected ") + plural(n) + ".";
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // query (the screen's URLSearchParams), onState(queryString) after each
    // load, formatDate, confirm(message, options) → Promise<boolean>,
    // setTimeout, clearTimeout}. Returns {reload, state}.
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
        opts.host.innerHTML = '<div data-rev-msg></div><div data-rev-grid></div>';
        var msgBox = opts.host.querySelector("[data-rev-msg]");
        var gridBox = opts.host.querySelector("[data-rev-grid]");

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
            var head = gridBox.querySelector("[data-rev-page-toggle]");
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
                var data = body && !body.error ? body.data : null;
                if (!data || !Array.isArray(data.reviews)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have products access." : ((body && body.error && body.error.message) || "Failed to load reviews.") });
                    return;
                }
                rows = data.reviews;
                total = Number(data.total) || 0;
                rows.forEach(function (r) { known[r.id] = r.title || r.id; });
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
                    paint({ error: "Failed to load reviews." });
                }
            });
        }

        // ask confirms a reject; approving needs no confirmation.
        function ask(action, text) {
            if (action !== "reject" || !opts.confirm) {
                return Promise.resolve(true);
            }
            return opts.confirm(text, { confirmLabel: "Reject", cancelLabel: "Cancel", danger: true });
        }

        function runBatch(action) {
            var ids = state.selected.slice();
            return ask(action, "Reject " + plural(ids.length) + "? They will be hidden from the storefront.").then(function (ok) {
                if (!ok) {
                    return;
                }
                setMessage("", null);
                return opts.api("/admin/reviews/batch", { method: "POST", body: JSON.stringify({ review_ids: ids, action: action }) }).then(function (body) {
                    if (!body || body.error || !body.data) {
                        setMessage(refusalText(body, known), "danger");
                        return;
                    }
                    state.selected = [];
                    setMessage(doneText(action, ids.length), "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Reviews could not be moderated. Nothing was changed.", "danger");
            });
        }

        function moderateReview(reviewID, action) {
            return ask(action, "Reject this review? It will be hidden from the storefront.").then(function (ok) {
                if (!ok) {
                    return;
                }
                return opts.api("/admin/reviews/" + encodeURIComponent(reviewID) + "/" + action, { method: "POST" }).then(function (body) {
                    if (!body || body.error) {
                        setMessage((body && body.error && body.error.message) || "Review moderation failed.", "danger");
                        return;
                    }
                    grid().toggle(state, reviewID, false);
                    setMessage(action === "approve" ? "Review approved." : "Review rejected.", "success");
                    return load();
                });
            }).catch(function () {
                setMessage("Review moderation failed.", "danger");
            });
        }

        function bind() {
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-rev-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-rev-filter");
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = gridBox.querySelector('[data-rev-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-rev-select]"), function (sel) {
                sel.addEventListener("change", function () {
                    state[sel.getAttribute("data-rev-select")] = String(sel.value || "");
                    state.offset = 0;
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-rev-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-rev-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-rev-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-rev-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-rev-page-toggle]");
            if (head) {
                head.addEventListener("change", function () {
                    grid().togglePage(state, selectableIDs(rows), head.checked);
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
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-rev-one]"), function (btn) {
                btn.addEventListener("click", function () {
                    moderateReview(btn.getAttribute("data-review-id"), btn.getAttribute("data-rev-one"));
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-rev-batch]"), function (btn) {
                btn.addEventListener("click", function () {
                    runBatch(btn.getAttribute("data-rev-batch"));
                });
            });
            var clear = gridBox.querySelector("[data-rev-clear]");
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
        selectableIDs: selectableIDs,
        gridHTML: gridHTML,
        refusalText: refusalText,
        doneText: doneText,
        mount: mount
    };

    root.ShopandaReviewsGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
