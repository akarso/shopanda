// PR-2154: the menu editor's category rules (same as cms.ValidateMenuItems).
const test = require("node:test");
const assert = require("node:assert/strict");
const nest = require("./dist/menu_nesting.js");

const url = (id, label, target, extra) => Object.assign({ id, parent_id: "", label, link_type: "url", link_target: target }, extra);
const cat = (id, label, extra) => Object.assign({ id, parent_id: "", label, link_type: "category", link_target: "c-" + id }, extra);
const page = (id, label, extra) => Object.assign({ id, parent_id: "", label, link_type: "page", link_target: "p-" + id }, extra);

test("the Categories link is a custom link to /categories", () => {
    assert.equal(nest.isCategoriesLink(url("a", "Categories", "/categories")), true);
    assert.equal(nest.isCategoriesLink(url("a", "All", " /categories/ ")), true);
    assert.equal(nest.isCategoriesLink({ id: "a", link_target: "/categories" }), true, "link_type defaults to url");
    for (const target of ["/categories/shoes", "/categoriesx", "https://x.test/categories", ""]) {
        assert.equal(nest.isCategoriesLink(url("a", "X", target)), false, target);
    }
    assert.equal(nest.isCategoriesLink(page("a", "Categories", { link_target: "/categories" })), false);
    assert.equal(nest.isCategoriesLink(null), false);
});

test("canShowTree: category links and the Categories link only", () => {
    assert.equal(nest.canShowTree(cat("s", "Shoes")), true);
    assert.equal(nest.canShowTree(url("a", "Categories", "/categories")), true);
    assert.equal(nest.canShowTree(url("h", "Home", "/")), false);
    assert.equal(nest.canShowTree(page("p", "About")), false);
    assert.equal(nest.canShowTree(undefined), false);
});

test("hasChildren", () => {
    const items = [cat("s", "Shoes"), cat("b", "Boots", { parent_id: "s" }), url("h", "Home", "/")];
    assert.equal(nest.hasChildren(items, "s"), true);
    assert.equal(nest.hasChildren(items, "h"), false);
    assert.equal(nest.hasChildren(items, ""), false, "top level is not a parent");
});

test("only categories nest under a category or the Categories link", () => {
    const all = url("all", "Categories", "/categories");
    assert.equal(nest.moveError([all, cat("b", "Boots", { parent_id: "all" })], "b"), "");
    assert.equal(nest.moveError([all, url("x", "About", "/about", { parent_id: "all" })], "x"),
        'Only categories can be nested under "Categories". Move "About" out.');
    assert.equal(nest.moveError([cat("s", "Shoes"), page("t", "Terms", { parent_id: "s" })], "t"),
        'Only categories can be nested under "Shoes". Move "Terms" out.');
    // Under other links anything nests.
    assert.equal(nest.moveError([url("h", "Help", "/help"), page("t", "Terms", { parent_id: "h" })], "t"), "");
    assert.equal(nest.moveError([page("a", "About"), cat("s", "Shoes", { parent_id: "a" })], "s"), "");
    // A top-level item or an unknown id has nothing to check.
    assert.equal(nest.moveError([url("x", "About", "/about")], "x"), "");
    assert.equal(nest.moveError([], "zz"), "");
});

test("nothing nests under a link that shows its tree", () => {
    const tree = cat("s", "Shoes", { show_category_tree: true });
    assert.equal(nest.moveError([tree, cat("b", "Boots", { parent_id: "s" })], "b"),
        '"Shoes" shows its category tree, so nothing can be nested under it. Turn off Show category tree or move "Boots" out.');
    const allTree = url("all", "Categories", "/categories", { show_category_tree: true });
    assert.match(nest.moveError([allTree, cat("b", "Boots", { parent_id: "all" })], "b"), /^"Categories" shows its category tree/);
    // A stray flag on a link that cannot show a tree does not count.
    assert.equal(nest.moveError([url("h", "Help", "/help", { show_category_tree: true }), page("t", "Terms", { parent_id: "h" })], "t"), "");
});

test("moveError checks only the moved item, so an old mixed menu can still be fixed", () => {
    const old = [cat("s", "Shoes", { show_category_tree: true }), cat("b", "Boots", { parent_id: "s" }), url("h", "Home", "/"), page("a", "About")];
    assert.equal(nest.moveError(old, "a"), "", "moving another item is allowed");
    const nestedElsewhere = old.concat([page("t", "Terms", { parent_id: "h" })]);
    assert.equal(nest.moveError(nestedElsewhere, "t"), "", "nesting another item elsewhere is allowed too");
    assert.notEqual(nest.nestingError(old), "", "saving it is not");
    assert.equal(nest.nestingError([cat("s", "Shoes"), cat("b", "Boots", { parent_id: "s" })]), "");
    assert.equal(nest.nestingError([]), "");
    assert.equal(nest.nestingError([url("all", "Categories", "/categories"), cat("b", "Boots", { parent_id: "all" }), url("x", "Sale", "/sale", { parent_id: "all" })]),
        'Only categories can be nested under "Categories". Move "Sale" out.');
});

test("names come through as text; the editor escapes them", () => {
    assert.equal(nest.moveError([cat("s", "<b>"), url("x", "", "/x", { parent_id: "s" })], "x"),
        'Only categories can be nested under "<b>". Move "menu item" out.');
});
