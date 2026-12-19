const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_pager.js");
const ui = require("./dist/product_linked_section.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

test("renderLinkedSectionHTML create vs edit", () => {
    assert.match(ui.renderLinkedSectionHTML(false), /Save the product/);
    assert.match(ui.renderLinkedSectionHTML(true), /data-linked-eligibility/);
    assert.match(ui.renderLinkedSectionHTML(true, true), /Requires linked parent is on/);
    assert.match(ui.renderLinkedSectionHTML(true, false), /Requires linked parent is off/);
});

test("parentsTableHTML has the paste form; the grid slot sits outside the table (PR-1947)", () => {
    const html = ui.parentsTableHTML([{ parent_product_id: "p1", name: "Card", slug: "card", type: "simple" }]);
    assert.match(html, /data-add-parent-form/);
    assert.match(html, /Card/);
    assert.doesNotMatch(html, /data-linked-parent-picker/, "re-rendering the table must not reset the grid");
    assert.match(ui.renderLinkedSectionHTML(true), /data-linked-parents><\/div>'?\s*<div data-linked-parent-picker><\/div>/);
});

test("esc escapes hostile names", () => {
    const html = ui.parentRowHTML({
        parent_product_id: "p1",
        name: '<img src=x onerror=alert(1)>',
        slug: 'a"b',
        type: "simple"
    });
    assert.match(html, /&lt;img/);
    assert.doesNotMatch(html, /<img src/);
    assert.match(html, /a&quot;b/);
});

test("parent grid marks allowed parents and this product, and adds the ticked ones", async () => {
    installPickerDOM();
    require("./dist/product_grid_picker.js");
    const root = document.createElement("div");
    root.innerHTML = ui.renderLinkedSectionHTML(true);
    const urls = [];
    const parents = ["p1"];
    const added = [];
    let done = null;
    const grid = ui.bindLinkedParentPicker(root, {
        productID: "self",
        api: async (url) => {
            urls.push(url);
            return { data: { products: [{ ID: "self", Name: "Ticket" }, { ID: "p1", Name: "Event" }, { ID: "p2", Name: "Show" }], total: 3 } };
        },
        isParent: (id) => parents.indexOf(id) >= 0,
        onAdd: async (id) => { added.push(id); return true; },
        onDone: (ok, failed) => { done = [ok, failed]; }
    });
    assert.ok(grid && typeof grid.reload === "function");
    const row2 = await waitFor(() => root.querySelector('[data-grid-row="p2"]'));
    assert.match(urls[0], /^\/admin\/products\?offset=0&limit=20&include_total=1$/, "all types, no type filter");
    assert.equal(root.querySelector('[data-grid-row="self"]').disabled, true);
    assert.equal(root.querySelector('[data-grid-row="p1"]').disabled, true);
    const marks = root.querySelectorAll("[data-grid-marked]");
    assert.equal(marks.length, 2);
    assert.match(root.querySelector("[data-linked-parent-grid]").innerHTML, /Ticket <span class="badge badge-muted" data-grid-marked>This product<\/span>/);
    row2.checked = true;
    row2.dispatchEvent({ type: "change" });
    root.querySelector("[data-grid-action]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => done));
    assert.deepEqual(added, ["p2"]);
    assert.deepEqual(done, [1, 0]);
    assert.match(root.querySelector("[data-linked-picker-msg]").innerHTML, /Added 1 parent\./);
    assert.equal(ui.bindLinkedParentPicker(root, { api: async () => ({}), onAdd: async () => true }), null, "binds once");
});

test("admin.js mounts the parent grid once and refreshes its marks after each load", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const start = src.indexOf("function bindLinkedEligibility(");
    const end = src.indexOf("function renderAssignmentsPage(", start);
    const loadStart = src.indexOf("function load() {", start);
    const loadEnd = src.indexOf("// PR-1947: the parent grid is mounted once", loadStart);
    assert.ok(start >= 0 && end > start && loadStart > start && loadEnd > loadStart);
    const chunk = src.slice(start, end);
    const loadChunk = src.slice(loadStart, loadEnd);
    assert.doesNotMatch(loadChunk, /bindLinkedParentPicker/, "load re-renders the table; the grid must not be re-mounted there");
    assert.match(loadChunk, /parentIDs = parents\.map/);
    assert.match(loadChunk, /parentGrid\.reload\(\)/);
    assert.match(chunk, /parentGrid = sectionAPI\.bindLinkedParentPicker\(host, \{/);
    assert.match(chunk, /isParent: function \(id\) \{ return parentIDs\.indexOf\(String\(id\)\) >= 0; \}/);
    assert.match(chunk, /if \(canWrite && sectionAPI\.bindLinkedParentPicker\)/);
});
