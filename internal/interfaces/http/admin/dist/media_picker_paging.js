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

    function pagerHTML(offset, limit, count, hasNext) {
        if (offset === 0 && !hasNext) {
            return "";
        }
        var range = count > 0 ? "Files " + (offset + 1) + "–" + (offset + count) : "No files";
        return '<nav class="products-pager" aria-label="Media pages">' +
            '<button type="button" class="secondary" data-media-picker-page="prev"' + (offset > 0 ? "" : " disabled") + ">Previous</button> " +
            '<span aria-live="polite">' + range + "</span> " +
            '<button type="button" class="secondary" data-media-picker-page="next"' + (hasNext ? "" : " disabled") + ">Next</button>" +
            "</nav>";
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
