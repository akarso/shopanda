// product_list_paging.js — Catalog → Products: pages of the product list and
// a selection that survives page changes, for bulk attribute edit
// (Phase 21 PR-2111).
(function (root) {
    "use strict";

    // pageURL asks for limit+1 rows: the extra row only tells whether a next
    // page exists and is not shown.
    function pageURL(offset, limit) {
        return "/admin/products?offset=" + offset + "&limit=" + (limit + 1);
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

    var api = {
        pageURL: pageURL,
        pageSlice: pageSlice,
        pagerHTML: pagerHTML,
        createSelection: createSelection
    };

    root.ShopandaProductListPaging = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
