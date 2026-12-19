// admin_icon_button.js: the one icon button of the admin (PR-2159). An icon
// from the admin sprite (icons.svg) on a square button, named by aria-label
// and title. Buttons differ only in kind (colour) and size, both from CSS:
// .admin-icon-button is 2.25rem (the control height) and 1.75rem inside
// .admin-table; kind "danger" adds .admin-button-danger. group() keeps
// neighbouring icon buttons a gap apart; sortMark() is the grid header
// sort arrow.
(function (root) {
    "use strict";

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;")
            .replace(/'/g, "&#39;");
    }

    // svg is a decorative icon from the admin sprite.
    function svg(id) {
        return '<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + esc(id) + '"></use></svg>';
    }

    // button renders one icon button. label is plain text (escaped here);
    // opts.attrs is extra attribute text the caller has already escaped,
    // e.g. 'data-doc-move="-1" data-id="…"'. opts.kind "danger" is red.
    function button(icon, label, opts) {
        opts = opts || {};
        var cls = "admin-icon-button" + (opts.kind === "danger" ? " admin-button-danger" : "");
        var name = esc(label);
        return '<button type="button" class="' + cls + '"' + (opts.attrs ? " " + opts.attrs : "") +
            ' aria-label="' + name + '" title="' + name + '"' + (opts.disabled ? " disabled" : "") + ">" +
            svg(icon) + "</button>";
    }

    // sortMark is the sort direction of a grid header (PR-2159b): the sprite
    // arrow, down when desc. Decorative: the th's aria-sort names the order.
    function sortMark(desc) {
        return '<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' +
            (desc ? "arrow-down" : "arrow-up") + '"></use></svg>';
    }

    // group wraps neighbouring icon buttons so they keep a gap between them.
    function group(html) {
        return html ? '<span class="admin-icon-group">' + html + "</span>" : "";
    }

    var api = { svg: svg, button: button, group: group, sortMark: sortMark };

    root.ShopandaAdminIcons = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
