// menu_nesting.js: the category rules of the menu editor (PR-2154), the
// same as cms.ValidateMenuItems on save. A category link or the Categories
// link (/categories) may show a generated category tree; a link shows
// either that tree or items nested by hand, never both; and under such a
// link only categories may be nested by hand.
(function (root) {
    "use strict";

    var CATEGORIES_PATH = "/categories";

    function str(v) {
        return String(v == null ? "" : v);
    }

    // isCategoriesLink: a custom link to the category index.
    function isCategoriesLink(item) {
        return !!item && (item.link_type || "url") === "url" && str(item.link_target).trim().replace(/\/$/, "") === CATEGORIES_PATH;
    }

    // canShowTree: a category link or the Categories link.
    function canShowTree(item) {
        return !!item && (item.link_type === "category" || isCategoriesLink(item));
    }

    function byID(items) {
        var out = {};
        (items || []).forEach(function (item) {
            out[str(item.id)] = item;
        });
        return out;
    }

    function hasChildren(items, id) {
        return (items || []).some(function (item) {
            return str(item.parent_id) !== "" && str(item.parent_id) === str(id);
        });
    }

    // childError is why child may not sit under parent, or "".
    function childError(parent, child) {
        if (!parent) {
            return "";
        }
        var parentName = '"' + str(parent.label || "menu item") + '"';
        var childName = '"' + str(child.label || "menu item") + '"';
        if (parent.show_category_tree && canShowTree(parent)) {
            return parentName + " shows its category tree, so nothing can be nested under it. Turn off Show category tree or move " + childName + " out.";
        }
        if (canShowTree(parent) && child.link_type !== "category") {
            return "Only categories can be nested under " + parentName + ". Move " + childName + " out.";
        }
        return "";
    }

    // moveError checks only the moved item against its new parent, so a
    // menu saved before PR-2154 with both a tree and nested items can still
    // be rearranged and fixed.
    function moveError(items, id) {
        var all = byID(items);
        var item = all[str(id)];
        if (!item || !str(item.parent_id)) {
            return "";
        }
        return childError(all[str(item.parent_id)], item);
    }

    // nestingError is the first broken rule in the whole list, or "".
    function nestingError(items) {
        var all = byID(items);
        for (var i = 0; i < (items || []).length; i++) {
            var item = items[i];
            var msg = childError(all[str(item.parent_id)], item);
            if (msg) {
                return msg;
            }
        }
        return "";
    }

    var api = {
        isCategoriesLink: isCategoriesLink,
        canShowTree: canShowTree,
        hasChildren: hasChildren,
        moveError: moveError,
        nestingError: nestingError
    };

    root.ShopandaMenuNesting = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
