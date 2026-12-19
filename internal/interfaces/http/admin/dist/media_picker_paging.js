// media_picker_paging.js — filename search and pages in the media picker
// dialog (Phase 21 PR-2113). Pure helpers; admin.js does the requests.
// Loaded before admin.js.
(function (root) {
    "use strict";

    var MAX_SEARCH = 100;

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // listURL asks for limit+1 files: the extra one only tells whether a next
    // page exists. type keeps one group (image, pdf); the image picker asks
    // for images, so documents do not show up as pictures (PR-1962c).
    function listURL(search, offset, limit, type) {
        var q = String(search || "").trim();
        return "/admin/media?offset=" + offset + "&limit=" + (limit + 1) + (type ? "&type=" + encodeURIComponent(type) : "") + (q ? "&q=" + encodeURIComponent(q) : "");
    }

    function searchHTML(search) {
        return '<form class="media-picker-search" role="search" data-media-picker-search>' +
            '<input type="search" name="q" maxlength="' + MAX_SEARCH + '" placeholder="Search file names" aria-label="Search file names" value="' + esc(search || "") + '"> ' +
            '<button type="submit" class="secondary">Search</button>' +
            "</form>";
    }

    function pageSlice(rows, limit) {
        var list = Array.isArray(rows) ? rows : [];
        return { rows: list.slice(0, limit), hasNext: list.length > limit };
    }

    // pagerHTML is the shared admin pager (PR-2151b): numbered pages when
    // the list answers a total, First / Previous / Next when it does not. A
    // single page shows no pager, to keep the dialog compact. No page size
    // choice: the dialog shows one fixed grid of thumbnails.
    function pagerHTML(offset, limit, hasNext, total) {
        if (offset === 0 && !hasNext) {
            return "";
        }
        return root.ShopandaAdminPager.pagerHTML({
            page: Math.floor(offset / limit) + 1,
            size: limit,
            total: typeof total === "number" ? total : null,
            hasNext: hasNext,
            noun: "Files",
            label: "Media pages"
        });
    }

    function emptyText(search) {
        var q = String(search || "").trim();
        return q ? "No files match “" + q + "”." : "No media uploaded yet.";
    }

    var api = {
        listURL: listURL,
        searchHTML: searchHTML,
        pageSlice: pageSlice,
        pagerHTML: pagerHTML,
        emptyText: emptyText
    };

    root.ShopandaMediaPickerPaging = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
