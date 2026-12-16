// customers_grid.js: the Customers screen as a paged grid with row
// checkboxes and one batch change (PR-1997b). GET /admin/customers serves
// the page with name and email filters (as you type) and a sort on status,
// verified and created (newest first by default). Ticks stay across pages
// and filters until the change runs or is cleared. "Change customers" opens
// the shared Change-row form (batch_change_form.js) with Status and Email
// verified; POST /admin/customers/batch applies it to every ticked customer,
// all or nothing. Admin-role accounts cannot be ticked (they are changed
// under Admin users). Uses ShopandaProductGridPicker's paging and tick
// helpers. Loaded before admin.js.
(function (root) {
    "use strict";

    var FIELDS = [
        { code: "status", label: "Status", type: "select", required: true, options: [{ value: "active", label: "Active" }, { value: "disabled", label: "Disabled" }] },
        { code: "email_verified", label: "Email verified", type: "boolean", trueLabel: "Verified", falseLabel: "Not verified" }
    ];
    var SORTS = [["status", "Status"], ["email_verified_at", "Verified"], ["created_at", "Created"]];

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

    function form() {
        return root.ShopandaBatchChangeForm;
    }

    function createState() {
        return { offset: 0, limit: 20, name: "", email: "", sort: "created_at", desc: true, selected: [] };
    }

    function queryURL(state) {
        var url = "/admin/customers?offset=" + state.offset + "&limit=" + state.limit;
        if (state.name.trim()) {
            url += "&name=" + encodeURIComponent(state.name.trim());
        }
        if (state.email.trim()) {
            url += "&email=" + encodeURIComponent(state.email.trim());
        }
        return url + "&sort=" + (state.desc ? "-" : "") + state.sort;
    }

    // sortBy sorts by a column; the sorted column again reverses it.
    function sortBy(state, key) {
        state.desc = state.sort === key ? !state.desc : false;
        state.sort = key;
        state.offset = 0;
    }

    function isAdminRow(row) {
        return !!row.role && row.role !== "customer";
    }

    function selectableIDs(rows) {
        return rows.filter(function (r) { return !isAdminRow(r); }).map(function (r) { return r.id; });
    }

    function fullName(row) {
        return ((row.first_name || "") + " " + (row.last_name || "")).trim();
    }

    // buildChanges reads the ticked fields into the batch body's changes.
    function buildChanges(entries) {
        var built = form().collect(FIELDS, entries);
        if (!built.ok) {
            return built;
        }
        if (built.count === 0) {
            return { ok: false, error: "Tick \"Change\" next to Status or Email verified." };
        }
        return { ok: true, changes: built.values };
    }

    function statusHTML(status) {
        var st = root.ShopandaAdminStatus;
        return st ? st.statusBadge(status || "unknown") : esc(status);
    }

    function headHTML(state, canWrite, ids) {
        var html = "<thead><tr>";
        if (canWrite) {
            var head = grid().pageSelection(state, ids);
            html += '<th scope="col"><input type="checkbox" data-cust-page-toggle aria-label="Select all customers on this page"' +
                (head === "all" ? " checked" : "") + (head === "some" ? ' data-indeterminate="1"' : "") + (ids.length ? "" : " disabled") + "></th>";
        }
        html += '<th scope="col">Name</th><th scope="col">Email</th><th scope="col">Role</th>';
        SORTS.forEach(function (s) {
            var active = state.sort === s[0];
            html += '<th scope="col" aria-sort="' + (active ? (state.desc ? "descending" : "ascending") : "none") + '">' +
                '<button type="button" class="admin-sort-button" data-cust-sort="' + s[0] + '">' + s[1] +
                (active ? (state.desc ? " ↓" : " ↑") : "") + "</button></th>";
        });
        return html + "</tr></thead>";
    }

    function rowHTML(state, row, view) {
        var html = "<tr>";
        if (view.canWrite) {
            var admin = isAdminRow(row);
            html += '<td><input type="checkbox" data-cust-row="' + esc(row.id) + '" aria-label="Select ' + esc(fullName(row) || row.email) + '"' +
                (admin ? " disabled" : (state.selected.indexOf(row.id) >= 0 ? " checked" : "")) + "></td>";
        }
        var name = fullName(row) || row.email || row.id;
        html += '<td><a href="/admin/customers/' + esc(row.id) + '" data-link>' + esc(name) + "</a>" +
            (isAdminRow(row) ? ' <span class="badge badge-muted" data-cust-admin>Admin user</span>' : "") + "</td>" +
            "<td>" + esc(row.email) + "</td><td>" + esc(row.role) + "</td>" +
            "<td>" + statusHTML(row.status) + "</td>" +
            "<td>" + (row.email_verified_at ? "Verified" : "Pending") + "</td>" +
            "<td>" + esc(view.formatDate ? view.formatDate(row.created_at) : String(row.created_at || "").substring(0, 10)) + "</td></tr>";
        return html;
    }

    // gridHTML renders filters, table, pager and the selection bar. view:
    // {canWrite, loading, error, formatDate}.
    function gridHTML(state, rows, total, view) {
        var cols = view.canWrite ? 7 : 6;
        var ids = selectableIDs(rows);
        var html = '<div class="product-grid-picker-filters">' +
            '<label>Name<input type="search" data-cust-filter="name" value="' + esc(state.name) + '" autocomplete="off"></label>' +
            '<label>Email<input type="search" data-cust-filter="email" value="' + esc(state.email) + '" autocomplete="off"></label></div>';
        html += '<table class="admin-table admin-table-list">' + headHTML(state, view.canWrite, ids) + "<tbody>";
        if (view.error) {
            html += '<tr><td colspan="' + cols + '" role="alert">' + esc(view.error) + "</td></tr>";
        } else if (view.loading) {
            html += '<tr><td colspan="' + cols + '">Loading…</td></tr>';
        } else if (!rows.length) {
            html += '<tr><td colspan="' + cols + '" class="admin-muted">No customers found.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += rowHTML(state, rows[i], view);
            }
        }
        var info = grid().pageInfo(state, total);
        html += "</tbody></table>" + '<div class="product-grid-picker-pager">' +
            '<button type="button" class="secondary" data-cust-page="prev"' + (info.hasPrev ? "" : " disabled") + ">Previous</button> " +
            "<span>Page " + info.page + " of " + info.pages + " (" + info.total + " customers)</span> " +
            '<button type="button" class="secondary" data-cust-page="next"' + (info.hasNext ? "" : " disabled") + ">Next</button> " +
            '<label>Per page<select data-cust-page-size>';
        grid().PAGE_SIZES.forEach(function (n) {
            html += '<option value="' + n + '"' + (n === state.limit ? " selected" : "") + ">" + n + "</option>";
        });
        html += "</select></label></div>";
        if (view.canWrite) {
            var n = state.selected.length;
            html += '<div class="product-grid-picker-actions">' +
                '<span role="status" aria-live="polite" data-cust-count>' + n + " selected</span> " +
                '<button type="button" data-cust-open' + (n ? "" : " disabled") + ">Change customers</button> " +
                '<button type="button" class="secondary" data-cust-clear' + (n ? "" : " disabled") + ">Clear selection</button></div>";
        }
        return html;
    }

    // formHTML is the batch form for n ticked customers.
    function formHTML(n) {
        return '<form data-cust-form>' +
            "<h3>Change <span data-cust-form-count>" + n + "</span> selected customer" + (n === 1 ? "" : "s") + "</h3>" +
            '<p>Tick "Change" next to each field to set. Disabling signs the customers out at once. Marking verified sends no email; a customer who was already verified keeps the date.</p>' +
            '<table class="admin-table"><thead><tr><th scope="col">Change</th><th scope="col">Field</th><th scope="col">Value</th></tr></thead><tbody>' +
            form().rowsHTML(FIELDS) + "</tbody></table>" +
            '<p><button type="submit" data-cust-submit>Apply to selected</button> <button type="button" class="secondary" data-cust-cancel>Cancel</button></p></form>';
    }

    // refusalText names the refused customers (by email when known).
    function refusalText(body, known) {
        var msg = (body && body.error && body.error.message) || "Customers could not be changed. Nothing was changed.";
        var rows = body && body.error && body.error.details && body.error.details.rows;
        if (!Array.isArray(rows) || !rows.length) {
            return msg;
        }
        return msg + " " + rows.map(function (r) {
            return (known[r.customer_id] || r.customer_id) + ": " + r.message;
        }).join("; ") + ".";
    }

    function doneText(data) {
        var n = Number(data.changed) || 0;
        var same = Number(data.unchanged) || 0;
        return "Changed " + n + " customer" + (n === 1 ? "" : "s") + "." +
            (same ? " " + same + " already had that setting." : "");
    }

    // mount renders the screen in opts.host. opts: {host, api, canWrite,
    // formatDate, confirm(message, options) → Promise<boolean>, setTimeout,
    // clearTimeout}. Returns {reload, state}.
    function mount(opts) {
        var state = createState();
        var rows = [];
        var total = 0;
        var known = {};
        var seq = 0;
        var timer = null;
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var canWrite = !!opts.canWrite;
        opts.host.innerHTML = '<div data-cust-msg></div><div data-cust-grid></div><div data-cust-panel></div>';
        var msgBox = opts.host.querySelector("[data-cust-msg]");
        var gridBox = opts.host.querySelector("[data-cust-grid]");
        var panel = opts.host.querySelector("[data-cust-panel]");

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
            var head = gridBox.querySelector("[data-cust-page-toggle]");
            if (head && head.getAttribute("data-indeterminate")) {
                head.indeterminate = true;
            }
            var count = panel.querySelector("[data-cust-form-count]");
            if (count) {
                if (!state.selected.length) {
                    panel.innerHTML = "";
                } else {
                    count.textContent = String(state.selected.length);
                }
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
                if (!data || !Array.isArray(data.customers)) {
                    rows = [];
                    total = 0;
                    var forbidden = body && body.error && body.error.code === "forbidden";
                    paint({ error: forbidden ? "Your account does not have customer access." : ((body && body.error && body.error.message) || "Failed to load customers.") });
                    return;
                }
                rows = data.customers;
                total = Number(data.total) || 0;
                rows.forEach(function (r) { known[r.id] = r.email || r.id; });
                if (!rows.length && state.offset > 0) {
                    state.offset = Math.max(0, state.offset - state.limit);
                    return load();
                }
                paint();
            }, function () {
                if (mine === seq) {
                    paint({ error: "Failed to load customers." });
                }
            });
        }

        function submit(formEl) {
            var built = buildChanges(form().readEntries(formEl, FIELDS));
            if (!built.ok) {
                setMessage(built.error, "danger");
                return;
            }
            var ids = state.selected.slice();
            var ask = built.changes.status === "disabled" && opts.confirm
                ? opts.confirm("Disable " + ids.length + " customer" + (ids.length === 1 ? "" : "s") + "? They are signed out at once.", { confirmLabel: "Disable", cancelLabel: "Cancel", danger: true })
                : Promise.resolve(true);
            ask.then(function (ok) {
                if (!ok) {
                    return;
                }
                var btn = formEl.querySelector("[data-cust-submit]");
                btn.disabled = true;
                return opts.api("/admin/customers/batch", { method: "POST", body: JSON.stringify({ customer_ids: ids, changes: built.changes }) }).then(function (body) {
                    if (!body || body.error || !body.data) {
                        btn.disabled = false;
                        setMessage(refusalText(body, known), "danger");
                        return;
                    }
                    state.selected = [];
                    setMessage(doneText(body.data), "success");
                    load();
                });
            }).catch(function () {
                setMessage("Customers could not be changed. Nothing was changed.", "danger");
            });
        }

        function openForm() {
            if (!state.selected.length) {
                return;
            }
            setMessage("", null);
            panel.innerHTML = formHTML(state.selected.length);
            var formEl = panel.querySelector("[data-cust-form]");
            form().bindToggles(formEl);
            formEl.querySelector("[data-cust-cancel]").addEventListener("click", function () {
                panel.innerHTML = "";
            });
            formEl.addEventListener("submit", function (e) {
                if (e && e.preventDefault) {
                    e.preventDefault();
                }
                submit(formEl);
            });
        }

        function bind() {
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-cust-filter]"), function (input) {
                input.addEventListener("input", function () {
                    var key = input.getAttribute("data-cust-filter");
                    state[key] = String(input.value || "");
                    state.offset = 0;
                    if (timer) {
                        cancel(timer);
                    }
                    timer = later(function () {
                        timer = null;
                        load().then(function () {
                            var again = gridBox.querySelector('[data-cust-filter="' + key + '"]');
                            if (again) {
                                again.focus();
                            }
                        });
                    }, grid().DEBOUNCE_MS);
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-cust-sort]"), function (btn) {
                btn.addEventListener("click", function () {
                    sortBy(state, btn.getAttribute("data-cust-sort"));
                    load();
                });
            });
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-cust-row]"), function (box) {
                box.addEventListener("change", function () {
                    grid().toggle(state, box.getAttribute("data-cust-row"), box.checked);
                    paint();
                });
            });
            var head = gridBox.querySelector("[data-cust-page-toggle]");
            if (head) {
                head.addEventListener("change", function () {
                    grid().togglePage(state, selectableIDs(rows), head.checked);
                    paint();
                });
            }
            Array.prototype.forEach.call(gridBox.querySelectorAll("[data-cust-page]"), function (btn) {
                btn.addEventListener("click", function () {
                    grid().step(state, btn.getAttribute("data-cust-page") === "next" ? 1 : -1, total);
                    load();
                });
            });
            var size = gridBox.querySelector("[data-cust-page-size]");
            if (size) {
                size.addEventListener("change", function () {
                    grid().setPageSize(state, size.value);
                    load();
                });
            }
            var clear = gridBox.querySelector("[data-cust-clear]");
            if (clear) {
                clear.addEventListener("click", function () {
                    state.selected = [];
                    paint();
                });
            }
            var open = gridBox.querySelector("[data-cust-open]");
            if (open) {
                open.addEventListener("click", openForm);
            }
        }

        paint({ loading: true });
        load();
        return { reload: load, state: state };
    }

    var api = {
        FIELDS: FIELDS,
        createState: createState,
        queryURL: queryURL,
        sortBy: sortBy,
        selectableIDs: selectableIDs,
        buildChanges: buildChanges,
        gridHTML: gridHTML,
        formHTML: formHTML,
        refusalText: refusalText,
        doneText: doneText,
        mount: mount
    };

    root.ShopandaCustomersGrid = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
