// admin_pager.js — the shared admin list pager (PR-1918b standard, slice h,
// PR-1918h). First, Previous, numbered pages around the current one with
// the first and last always shown (1 … 4 5 [6] 7 8 … 100), Next, Last, the
// row range ("Texts 51–100 of 4,812") in a status region, and an optional
// page size select, laid out as Per page | range | page buttons (PR-2151).
// An empty list (total 0) gets no pager. A list without a total (counting is expensive) gets
// First / Previous / Next only. Buttons carry data-pager-page (the target
// page); the size select carries data-pager-size. Loaded before admin.js;
// also CommonJS-exported for Node tests.
(function (root) {
    "use strict";

    var AROUND = 2;

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function count(n) {
        return Number(n).toLocaleString("en-US");
    }

    // pageItems lists the page numbers to show; "gap" stands for skipped
    // pages. The current page has AROUND neighbours on each side; first and
    // last are always shown, and a gap of one page shows that page instead.
    function pageItems(page, pages) {
        var out = [];
        var from = Math.max(1, page - AROUND);
        var to = Math.min(pages, page + AROUND);
        if (from > 1) {
            out.push(1);
            if (from === 3) {
                out.push(2);
            } else if (from > 3) {
                out.push("gap");
            }
        }
        for (var p = from; p <= to; p++) {
            out.push(p);
        }
        if (to < pages) {
            if (to === pages - 2) {
                out.push(pages - 1);
            } else if (to < pages - 2) {
                out.push("gap");
            }
            out.push(pages);
        }
        return out;
    }

    // clampPage keeps page within 1..pages.
    function clampPage(page, pages) {
        return Math.min(Math.max(1, Math.floor(Number(page)) || 1), Math.max(1, pages));
    }

    // rangeText is "Noun a–b of total" (or "No noun" when empty).
    function rangeText(page, size, total, noun) {
        if (!total) {
            return "No " + noun.toLowerCase();
        }
        var first = (page - 1) * size + 1;
        var last = Math.min(total, page * size);
        return noun + " " + count(first) + "–" + count(last) + " of " + count(total);
    }

    function button(label, target, disabled, aria) {
        return '<button type="button" class="secondary outline" data-pager-page="' + target + '"' +
            (aria ? ' aria-label="' + esc(aria) + '"' : "") + (disabled ? " disabled" : "") + ">" + esc(label) + "</button>";
    }

    // pagerHTML renders the pager. opts: {page, size, total (omit or null
    // when unknown), hasNext (only without a total), noun ("Texts"), label
    // (nav label, default "Pages"), sizes ([20, 50, 100] to show the size
    // select)}.
    function pagerHTML(opts) {
        var size = opts.size;
        var noun = opts.noun || "Rows";
        var known = opts.total != null;
        if (known && !opts.total) {
            return ""; // empty list: the table says so (PR-2151)
        }
        var pages = known ? Math.max(1, Math.ceil(opts.total / size)) : null;
        var page = known ? clampPage(opts.page, pages) : Math.max(1, Math.floor(opts.page) || 1);
        var first = page <= 1;
        var last = known ? page >= pages : !opts.hasNext;
        var html = '<div class="admin-pager-pages">' +
            button("First", 1, first) + button("Previous", page - 1, first);
        if (known) {
            var items = pageItems(page, pages);
            for (var i = 0; i < items.length; i++) {
                if (items[i] === "gap") {
                    html += '<span class="admin-pager-gap" aria-hidden="true">…</span>';
                } else if (items[i] === page) {
                    html += '<button type="button" class="admin-pager-current" data-pager-page="' + page + '" aria-current="page" aria-label="Page ' + page + '">' + page + "</button>";
                } else {
                    html += button(String(items[i]), items[i], false, "Page " + items[i]);
                }
            }
        }
        html += button("Next", page + 1, last);
        if (known) {
            html += button("Last", pages, last);
        }
        html += "</div>";
        // Three zones (PR-2151): Per page at the start, the row range in the
        // middle, the page buttons at the end. The start zone is there even
        // without a size select, so the range stays centred.
        var start = '<div class="admin-pager-start">';
        if (opts.sizes && opts.sizes.length) {
            start += '<label class="admin-pager-size">Per page <select data-pager-size>';
            for (var s = 0; s < opts.sizes.length; s++) {
                start += '<option value="' + opts.sizes[s] + '"' + (opts.sizes[s] === size ? " selected" : "") + ">" + opts.sizes[s] + "</option>";
            }
            start += "</select></label>";
        }
        start += "</div>";
        var range = '<span class="admin-pager-range" role="status" aria-live="polite">' +
            esc(known ? rangeText(page, size, opts.total, noun) : noun + " from " + count((page - 1) * size + 1)) + "</span>";
        return '<nav class="admin-pager" aria-label="' + esc(opts.label || "Pages") + '">' + start + range + html + "</nav>";
    }

    // bind wires a rendered pager in host: onPage(page) for a page button,
    // onSize(size) for the size select.
    function bind(host, onPage, onSize) {
        var buttons = host.querySelectorAll("[data-pager-page]");
        Array.prototype.forEach.call(buttons, function (btn) {
            btn.addEventListener("click", function () {
                if (!btn.disabled && btn.getAttribute("aria-current") !== "page") {
                    onPage(Number(btn.getAttribute("data-pager-page")));
                }
            });
        });
        var select = host.querySelector("[data-pager-size]");
        if (select && onSize) {
            select.addEventListener("change", function () {
                onSize(Number(select.value));
            });
        }
    }

    var api = {
        pageItems: pageItems,
        clampPage: clampPage,
        rangeText: rangeText,
        pagerHTML: pagerHTML,
        bind: bind
    };

    root.ShopandaAdminPager = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
