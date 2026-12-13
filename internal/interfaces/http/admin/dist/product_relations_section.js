// product_relations_section.js — Upsells and cross-sells on the product form (PR-1980).
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    var KINDS = [
        { kind: "upsell", title: "Upsells", hint: "Shown on this product's page under “You may also like”." },
        { kind: "cross_sell", title: "Cross-sells", hint: "Shown in the cart while this product is in it." }
    ];
    var MAX_RELATED = 20;
    var PRODUCT_PAGE_LIMIT = 100;
    var SEARCH_RESULTS = 20;
    var MAX_PRODUCTS_LOADED = 1000; // search covers the newest 1000 products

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

    // searchCandidates matches name or slug (case-insensitive) among loaded
    // products, skipping the product itself and ones already listed.
    function searchCandidates(products, query, productID, listed) {
        var q = String(query || "").trim().toLowerCase();
        if (!q) {
            return [];
        }
        var skip = {};
        skip[productID] = true;
        (listed || []).forEach(function (row) { skip[row.id] = true; });
        var out = [];
        for (var i = 0; i < (products || []).length && out.length < SEARCH_RESULTS; i++) {
            var p = products[i];
            if (!p || skip[p.id]) {
                continue;
            }
            if (p.name.toLowerCase().indexOf(q) >= 0 || p.slug.toLowerCase().indexOf(q) >= 0) {
                out.push(p);
            }
        }
        return out;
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
                html += ' <button type="button" data-relation-move="-1" data-kind="' + kind + '" data-id="' + esc(row.id) + '"' + (i === 0 ? ' disabled' : '') + ' aria-label="Move ' + esc(row.name || row.id) + ' up">↑</button>' +
                    '<button type="button" data-relation-move="1" data-kind="' + kind + '" data-id="' + esc(row.id) + '"' + (i === rows.length - 1 ? ' disabled' : '') + ' aria-label="Move ' + esc(row.name || row.id) + ' down">↓</button>' +
                    '<button type="button" data-relation-remove data-kind="' + kind + '" data-id="' + esc(row.id) + '">Remove</button>';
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

    function sectionHTML(state) {
        var html = '<h3>Related products</h3><div data-relations-msg></div>';
        KINDS.forEach(function (k) {
            var rows = state.lists[k.kind] || [];
            html += '<section class="product-relations" data-relations-kind="' + k.kind + '">' +
                '<h4>' + esc(k.title) + '</h4><p class="settings-scope-note">' + esc(k.hint) + ' Up to ' + MAX_RELATED + ', in this order.</p>' +
                listHTML(k.kind, rows, state.canWrite);
            if (state.canWrite) {
                html += '<label>Add a product <input type="search" data-relation-search data-kind="' + k.kind + '" placeholder="Name or slug" value="' + esc(state.search[k.kind] || "") + '"></label>' +
                    resultsHTML(k.kind, searchCandidates(state.products, state.search[k.kind], state.productID, rows));
            }
            html += '</section>';
        });
        if (state.canWrite) {
            html += '<div class="admin-form-actions"><button type="button" data-relations-save>Save related products</button></div>';
        }
        return html;
    }

    // bindRelationsSection loads the lists and the product catalog (pages of
    // 100) and wires add / reorder / remove / save. opts: {productID, api,
    // canWrite}. Saves send both lists with PUT.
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
            products: []
        };
        var focusKind = "";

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

        function render() {
            host.innerHTML = sectionHTML(state);
            host.querySelectorAll("[data-relation-search]").forEach(function (input) {
                input.addEventListener("input", function () {
                    var kind = input.getAttribute("data-kind");
                    state.search[kind] = input.value || "";
                    focusKind = kind;
                    render();
                });
                if (input.getAttribute("data-kind") === focusKind && typeof input.focus === "function") {
                    input.focus();
                }
            });
            host.querySelectorAll("[data-relation-add]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    var kind = btn.getAttribute("data-kind");
                    var id = btn.getAttribute("data-id");
                    var row = state.products.filter(function (p) { return p.id === id; })[0];
                    state.lists[kind] = addRelated(state.lists[kind], row, state.productID);
                    state.search[kind] = "";
                    render();
                });
            });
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

        function loadProducts(offset) {
            return opts.api("/admin/products?offset=" + offset + "&limit=" + PRODUCT_PAGE_LIMIT).then(function (body) {
                var page = (body && body.data && body.data.products) || [];
                state.products = state.products.concat(page.map(rowFrom));
                if (page.length >= PRODUCT_PAGE_LIMIT && state.products.length < MAX_PRODUCTS_LOADED) {
                    return loadProducts(offset + page.length);
                }
                return null;
            });
        }

        host.innerHTML = '<p class="settings-scope-note">Loading related products…</p>';
        var loads = [opts.api(base).then(applyLists)];
        if (state.canWrite) {
            loads.push(loadProducts(0));
        }
        return Promise.all(loads).then(render).catch(function (err) {
            render();
            setMessage((err && err.message) || "Failed to load related products.", true);
        });
    }

    var api = {
        MAX_RELATED: MAX_RELATED,
        addRelated: addRelated,
        removeRelated: removeRelated,
        moveRelated: moveRelated,
        searchCandidates: searchCandidates,
        payloadFrom: payloadFrom,
        sectionHTML: sectionHTML,
        bindRelationsSection: bindRelationsSection
    };
    root.ShopandaProductRelationsSection = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof window !== "undefined" ? window : globalThis);
