// product_relations_section.js — Upsells and cross-sells on the product form (PR-1980).
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    var KINDS = [
        { kind: "upsell", title: "Upsells", hint: "Shown on this product's page under “You may also like”." },
        { kind: "cross_sell", title: "Cross-sells", hint: "Shown in the cart while this product is in it." }
    ];
    var MAX_RELATED = 20;
    var SEARCH_RESULTS = 20;
    // Enough rows to still show SEARCH_RESULTS after dropping the product
    // itself and everything already listed.
    var SEARCH_FETCH = SEARCH_RESULTS + MAX_RELATED + 1;
    var SEARCH_DEBOUNCE_MS = 250;

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function rowFrom(raw) {
        raw = raw || {};
        return {
            id: String(raw.id || raw.ID || ""),
            name: String(raw.name || raw.Name || ""),
            slug: String(raw.slug || raw.Slug || ""),
            status: String(raw.status || raw.Status || "")
        };
    }

    // addRelated returns a new list with row at the end; unchanged when the
    // row is the product itself, already listed, or the list is full.
    function addRelated(list, row, productID) {
        list = list || [];
        if (!row || !row.id || row.id === productID || list.length >= MAX_RELATED) {
            return list;
        }
        for (var i = 0; i < list.length; i++) {
            if (list[i].id === row.id) {
                return list;
            }
        }
        return list.concat([row]);
    }

    function removeRelated(list, id) {
        return (list || []).filter(function (row) { return row.id !== id; });
    }

    // moveRelated moves id by delta (-1 up, +1 down) within bounds.
    function moveRelated(list, id, delta) {
        list = (list || []).slice();
        for (var i = 0; i < list.length; i++) {
            if (list[i].id !== id) {
                continue;
            }
            var j = i + delta;
            if (j < 0 || j >= list.length) {
                return list;
            }
            var tmp = list[i];
            list[i] = list[j];
            list[j] = tmp;
            return list;
        }
        return list;
    }

    // pickCandidates keeps the server's matches (name, slug or SKU), skipping
    // the product itself and ones already listed (PR-2112).
    function pickCandidates(results, productID, listed) {
        var skip = {};
        skip[productID] = true;
        (listed || []).forEach(function (row) { skip[row.id] = true; });
        var out = [];
        for (var i = 0; i < (results || []).length && out.length < SEARCH_RESULTS; i++) {
            var p = results[i];
            if (p && !skip[p.id]) {
                out.push(p);
            }
        }
        return out;
    }

    function searchURL(text) {
        return "/admin/products?q=" + encodeURIComponent(String(text || "").trim()) + "&limit=" + SEARCH_FETCH;
    }

    // createSearch runs one server search per kind: waits debounceMs after
    // the last keystroke, and drops answers to older text. opts: {api,
    // debounceMs, onChange(kind)}. Status: "" | "searching" | "none" | "error".
    function createSearch(opts) {
        var wait = opts.debounceMs == null ? SEARCH_DEBOUNCE_MS : opts.debounceMs;
        var byKind = {};

        function slot(kind) {
            if (!byKind[kind]) {
                byKind[kind] = { seq: 0, timer: null, results: [], status: "", error: "" };
            }
            return byKind[kind];
        }

        function settle(s, kind, mine, results, status, error) {
            if (mine !== s.seq) {
                return;
            }
            s.results = results;
            s.status = status;
            s.error = error || "";
            opts.onChange(kind);
        }

        function run(kind, text, mine) {
            var s = slot(kind);
            Promise.resolve().then(function () { return opts.api(searchURL(text)); }).then(function (body) {
                if (!body || body.error) {
                    settle(s, kind, mine, [], "error", (body && body.error && body.error.message) || "Search failed.");
                    return;
                }
                var rows = ((body.data && body.data.products) || []).map(rowFrom);
                settle(s, kind, mine, rows, rows.length ? "" : "none");
            }, function () {
                settle(s, kind, mine, [], "error", "Search failed. Check your connection and try again.");
            });
        }

        function set(kind, text) {
            var s = slot(kind);
            s.seq += 1;
            var mine = s.seq;
            clearTimeout(s.timer);
            if (!String(text || "").trim()) {
                s.results = [];
                s.status = "";
                s.error = "";
                return;
            }
            s.status = "searching";
            s.timer = setTimeout(function () { run(kind, text, mine); }, wait);
        }

        return {
            set: set,
            results: function (kind) { return slot(kind).results; },
            status: function (kind) { return slot(kind).status; },
            error: function (kind) { return slot(kind).error; }
        };
    }

    function searchStatusHTML(state, kind) {
        var status = (state.status || {})[kind] || "";
        if (status === "searching") {
            return '<p class="settings-scope-note" role="status">Searching…</p>';
        }
        if (status === "none") {
            return '<p class="settings-scope-note" role="status">No products match.</p>';
        }
        if (status === "error") {
            return '<p role="alert">' + esc((state.errors || {})[kind] || "Search failed.") + '</p>';
        }
        return "";
    }

    function payloadFrom(state) {
        var out = {};
        KINDS.forEach(function (k) {
            out[k.kind] = (state.lists[k.kind] || []).map(function (row) { return row.id; });
        });
        return out;
    }

    function listHTML(kind, rows, canWrite) {
        if (!rows.length) {
            return '<p class="settings-scope-note">None yet.</p>';
        }
        var html = '<ol class="product-relations__list">';
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i];
            html += '<li data-related-id="' + esc(row.id) + '"><span>' + esc(row.name || row.id) + '</span>' +
                (row.slug ? ' <code>' + esc(row.slug) + '</code>' : '') +
                (row.status && row.status !== "active" ? ' <em>(' + esc(row.status) + ')</em>' : '');
            if (canWrite) {
                // PR-2159: the admin icon buttons (admin_icon_button.js).
                var icons = root.ShopandaAdminIcons;
                var ref = 'data-kind="' + kind + '" data-id="' + esc(row.id) + '"';
                html += ' ' + icons.group(
                    icons.button("arrow-up", "Move " + (row.name || row.id) + " up", { attrs: 'data-relation-move="-1" ' + ref, disabled: i === 0 }) +
                    icons.button("arrow-down", "Move " + (row.name || row.id) + " down", { attrs: 'data-relation-move="1" ' + ref, disabled: i === rows.length - 1 })) +
                    ' <button type="button" data-relation-remove ' + ref + '>Remove</button>';
            }
            html += '</li>';
        }
        return html + '</ol>';
    }

    function resultsHTML(kind, rows) {
        var html = '';
        for (var i = 0; i < rows.length; i++) {
            html += '<li><button type="button" data-relation-add data-kind="' + kind + '" data-id="' + esc(rows[i].id) + '">' +
                esc(rows[i].name || rows[i].id) + (rows[i].slug ? ' <code>' + esc(rows[i].slug) + '</code>' : '') + '</button></li>';
        }
        return html ? '<ul class="product-relations__results">' + html + '</ul>' : '';
    }

    // searchResultsHTML is the search status and the products to add for one
    // kind. It is redrawn alone while typing, so the search box is never
    // replaced under the cursor (PR-2158).
    function searchResultsHTML(state, kind) {
        var rows = state.lists[kind] || [];
        return searchStatusHTML(state, kind) +
            resultsHTML(kind, pickCandidates((state.results || {})[kind], state.productID, rows));
    }

    function sectionHTML(state) {
        var html = '<h3>Related products</h3><div data-relations-msg></div>';
        KINDS.forEach(function (k) {
            var rows = state.lists[k.kind] || [];
            html += '<section class="product-relations" data-relations-kind="' + k.kind + '">' +
                '<h4>' + esc(k.title) + '</h4><p class="settings-scope-note">' + esc(k.hint) + ' Up to ' + MAX_RELATED + ', in this order.</p>' +
                listHTML(k.kind, rows, state.canWrite);
            if (state.canWrite) {
                html += '<div class="admin-form"><label>Add a product <input type="search" data-relation-search data-kind="' + k.kind + '" placeholder="Name, slug or SKU" value="' + esc(state.search[k.kind] || "") + '"></label></div>' +
                    '<div data-relation-results data-kind="' + k.kind + '">' + searchResultsHTML(state, k.kind) + '</div>';
            }
            html += '</section>';
        });
        if (state.canWrite) {
            html += '<div class="admin-form-actions"><button type="button" data-relations-save>Save related products</button></div>';
        }
        return html;
    }

    // bindRelationsSection loads the lists and wires search (on the server),
    // add / reorder / remove / save. opts: {productID, api, canWrite,
    // debounceMs}. Saves send both lists with PUT.
    function bindRelationsSection(host, opts) {
        opts = opts || {};
        if (!host || !opts.productID || typeof opts.api !== "function") {
            return null;
        }
        var base = "/admin/products/" + encodeURIComponent(opts.productID) + "/relations";
        var state = {
            productID: opts.productID,
            canWrite: !!opts.canWrite,
            lists: { upsell: [], cross_sell: [] },
            search: { upsell: "", cross_sell: "" },
            results: {},
            status: {},
            errors: {}
        };
        var searcher = createSearch({
            api: opts.api,
            debounceMs: opts.debounceMs,
            onChange: function (kind) { renderResults(kind); }
        });

        function setMessage(text, isError) {
            var el = host.querySelector("[data-relations-msg]");
            if (el) {
                el.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status"') + '>' + esc(text) + '</p>' : "";
            }
        }

        function applyLists(body) {
            if (!body || body.error) {
                throw new Error((body && body.error && body.error.message) || "Failed to load related products.");
            }
            var data = body.data || {};
            KINDS.forEach(function (k) {
                state.lists[k.kind] = (data[k.kind] || []).map(rowFrom);
            });
        }

        function readSearch(kind) {
            state.results[kind] = searcher.results(kind);
            state.status[kind] = searcher.status(kind);
            state.errors[kind] = searcher.error(kind);
        }

        function bindAdd(scope) {
            scope.querySelectorAll("[data-relation-add]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    var kind = btn.getAttribute("data-kind");
                    var id = btn.getAttribute("data-id");
                    var row = searcher.results(kind).filter(function (p) { return p.id === id; })[0];
                    state.lists[kind] = addRelated(state.lists[kind], row, state.productID);
                    state.search[kind] = "";
                    searcher.set(kind, "");
                    render();
                    var input = host.querySelector('[data-relation-search][data-kind="' + kind + '"]');
                    if (input && typeof input.focus === "function") {
                        input.focus();
                    }
                });
            });
        }

        // renderResults redraws one kind's status and results only; the
        // search box keeps its text, cursor and focus.
        function renderResults(kind) {
            readSearch(kind);
            var box = host.querySelector('[data-relation-results][data-kind="' + kind + '"]');
            if (!box) {
                return;
            }
            box.innerHTML = searchResultsHTML(state, kind);
            bindAdd(box);
        }

        function render() {
            KINDS.forEach(function (k) { readSearch(k.kind); });
            host.innerHTML = sectionHTML(state);
            host.querySelectorAll("[data-relation-search]").forEach(function (input) {
                input.addEventListener("input", function () {
                    var kind = input.getAttribute("data-kind");
                    state.search[kind] = input.value || "";
                    searcher.set(kind, state.search[kind]);
                    renderResults(kind);
                });
            });
            bindAdd(host);
            host.querySelectorAll("[data-relation-move]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    var kind = btn.getAttribute("data-kind");
                    state.lists[kind] = moveRelated(state.lists[kind], btn.getAttribute("data-id"), parseInt(btn.getAttribute("data-relation-move"), 10));
                    render();
                });
            });
            host.querySelectorAll("[data-relation-remove]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    var kind = btn.getAttribute("data-kind");
                    state.lists[kind] = removeRelated(state.lists[kind], btn.getAttribute("data-id"));
                    render();
                });
            });
            var save = host.querySelector("[data-relations-save]");
            if (save) {
                save.addEventListener("click", function () {
                    save.disabled = true;
                    opts.api(base, { method: "PUT", body: JSON.stringify(payloadFrom(state)) }).then(function (body) {
                        applyLists(body);
                        render();
                        setMessage("Related products saved.", false);
                    }).catch(function (err) {
                        save.disabled = false;
                        setMessage((err && err.message) || "Failed to save related products.", true);
                    });
                });
            }
        }

        host.innerHTML = '<p class="settings-scope-note">Loading related products…</p>';
        return opts.api(base).then(applyLists).then(render).catch(function (err) {
            render();
            setMessage((err && err.message) || "Failed to load related products.", true);
        });
    }

    var api = {
        MAX_RELATED: MAX_RELATED,
        addRelated: addRelated,
        removeRelated: removeRelated,
        moveRelated: moveRelated,
        pickCandidates: pickCandidates,
        searchURL: searchURL,
        createSearch: createSearch,
        payloadFrom: payloadFrom,
        sectionHTML: sectionHTML,
        bindRelationsSection: bindRelationsSection
    };
    root.ShopandaProductRelationsSection = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof window !== "undefined" ? window : globalThis);
