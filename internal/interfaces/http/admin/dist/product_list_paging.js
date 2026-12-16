// product_list_paging.js — Catalog → Products: pages of the product list and
// a selection that survives page changes, for bulk attribute edit
// (Phase 21 PR-2111), and the "weight missing" filter (PR-2115).
(function (root) {
    "use strict";

    // pageURL asks for limit+1 rows: the extra row only tells whether a next
    // page exists and is not shown.
    function pageURL(offset, limit, filters) {
        var url = "/admin/products?offset=" + offset + "&limit=" + (limit + 1);
        if (filters && filters.weightMissing) {
            url += "&weight_missing=true";
        }
        return url;
    }

    // Weight missing = ships by weight, but neither the product nor every
    // variant has a weight (PR-2115).
    function filterHTML(filters) {
        var on = !!(filters && filters.weightMissing);
        return '<div class="products-filters"><label>' +
            '<input type="checkbox" data-products-filter="weight_missing"' + (on ? " checked" : "") + "> " +
            "Only products missing a weight</label></div>";
    }

    function emptyText(filters) {
        return filters && filters.weightMissing
            ? "Every product that ships by weight has one."
            : "No products.";
    }

    function pageSlice(products, limit) {
        var list = Array.isArray(products) ? products : [];
        return { rows: list.slice(0, limit), hasNext: list.length > limit };
    }

    function pagerHTML(offset, limit, count, hasNext) {
        var range = count > 0
            ? "Products " + (offset + 1) + "–" + (offset + count)
            : "No products";
        return '<nav class="products-pager" aria-label="Product list pages">' +
            '<button type="button" data-products-page="prev"' + (offset > 0 ? "" : " disabled") + ">Previous</button> " +
            '<span aria-live="polite">' + range + "</span> " +
            '<button type="button" data-products-page="next"' + (hasNext ? "" : " disabled") + ">Next</button>" +
            "</nav>";
    }

    // createSelection holds picked product ids in pick order.
    function createSelection() {
        var ids = [];
        return {
            has: function (id) { return ids.indexOf(id) >= 0; },
            set: function (id, on) {
                if (!id) {
                    return;
                }
                var i = ids.indexOf(id);
                if (on && i < 0) {
                    ids.push(id);
                } else if (!on && i >= 0) {
                    ids.splice(i, 1);
                }
            },
            list: function () { return ids.slice(); },
            size: function () { return ids.length; },
            clear: function () { ids = []; }
        };
    }

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // skuCellHTML is the list's SKU cell (PR-1958): the first SKU linked to
    // the edit screen, "+N more" when the product has more variants (all
    // loaded SKUs in the title), "—" with no variants. skus undefined (not
    // loaded) is an empty cell.
    function skuCellHTML(skus, variantCount, href) {
        if (!Array.isArray(skus)) {
            return "<td></td>";
        }
        if (skus.length === 0) {
            return '<td class="admin-muted">\u2014</td>';
        }
        var count = Math.max(Number(variantCount) || 0, skus.length);
        var ref = '<code class="admin-ref">' + esc(skus[0]) + "</code>";
        var html = href ? '<a href="' + esc(href) + '" data-link>' + ref + "</a>" : ref;
        if (count > 1) {
            var title = skus.join(", ") + (count > skus.length ? ", \u2026" : "");
            return '<td title="' + esc(title) + '">' + html + ' <span class="admin-muted">+' + (count - 1) + " more</span></td>";
        }
        return "<td>" + html + "</td>";
    }

    var api = {
        skuCellHTML: skuCellHTML,
        pageURL: pageURL,
        filterHTML: filterHTML,
        emptyText: emptyText,
        pageSlice: pageSlice,
        pagerHTML: pagerHTML,
        createSelection: createSelection
    };

    root.ShopandaProductListPaging = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
