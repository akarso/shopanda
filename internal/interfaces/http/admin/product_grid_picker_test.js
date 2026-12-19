const test = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_pager.js");
require("./dist/product_list_paging.js");
const grid = require("./dist/product_grid_picker.js");

// PR-1918: server-side filters and paging, ticks kept across pages.
test("queryURL asks the server for the page, filters and the total", () => {
    const s = grid.createState({ not_in_category_id: "cat 1" });
    assert.equal(grid.queryURL(s), "/admin/products?offset=0&limit=20&include_total=1&not_in_category_id=cat%201");
    grid.setFilter(s, "sku", "  MUG-1 ");
    grid.setFilter(s, "name", "red & blue");
    assert.equal(grid.queryURL(s), "/admin/products?offset=0&limit=20&include_total=1&not_in_category_id=cat%201&sku=MUG-1&name=red%20%26%20blue");
    grid.setFilter(s, "bogus", "x");
    assert.equal(s.bogus, undefined);
});

test("filters and page size go back to the first page", () => {
    const s = grid.createState();
    s.offset = 40;
    grid.setFilter(s, "name", "mug");
    assert.equal(s.offset, 0);
    s.offset = 40;
    grid.setPageSize(s, "50");
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 0);
    grid.setPageSize(s, 7);
    assert.equal(s.limit, 50, "unknown sizes are ignored");
    grid.setPageSize(s, 200);
    assert.equal(s.limit, 200, "200 a page (PR-2152)");
    assert.deepEqual(grid.PAGE_SIZES, [20, 50, 100, 200]);
});

test("paging stays within the total", () => {
    const s = grid.createState();
    assert.deepEqual(grid.pageInfo(s, 45), { page: 1, pages: 3, total: 45, hasPrev: false, hasNext: true });
    grid.goToPage(s, 3, 45);
    assert.deepEqual(grid.pageInfo(s, 45), { page: 3, pages: 3, total: 45, hasPrev: true, hasNext: false });
    grid.goToPage(s, 4, 45);
    assert.equal(s.offset, 40, "no page past the last");
    grid.goToPage(s, Infinity, 45);
    assert.equal(s.offset, 40, "Infinity is the last page");
    grid.goToPage(s, 2, 45);
    assert.equal(s.offset, 20);
    grid.goToPage(s, 0, 45);
    assert.equal(s.offset, 0, "no page before the first");
    grid.goToPage(s, -3, 45);
    assert.equal(s.offset, 0, "a negative page is the first page");
    grid.goToPage(s, "x", 45);
    assert.equal(s.offset, 0, "not a number is the first page");
    s.limit = 50;
    grid.goToPage(s, 2, 120);
    assert.equal(s.offset, 50, "offset follows the page size");
    grid.goToPage(s, 3, 0);
    assert.equal(s.offset, 0, "an empty list has one page");
    assert.deepEqual(grid.pageInfo(grid.createState(), 0), { page: 1, pages: 1, total: 0, hasPrev: false, hasNext: false });
});

test("ticks survive page and filter changes; header checkbox covers the page", () => {
    const s = grid.createState();
    grid.toggle(s, "a", true);
    grid.goToPage(s, 2, 100);
    grid.setFilter(s, "sku", "X");
    grid.togglePage(s, ["b", "c"], true);
    assert.deepEqual(s.selected, ["a", "b", "c"]);
    assert.equal(grid.pageSelection(s, ["b", "c"]), "all");
    assert.equal(grid.pageSelection(s, ["c", "d"]), "some");
    assert.equal(grid.pageSelection(s, ["d"]), "none");
    assert.equal(grid.pageSelection(s, []), "none");
    grid.togglePage(s, ["b", "c"], false);
    assert.deepEqual(s.selected, ["a"]);
    grid.toggle(s, "a", true);
    assert.deepEqual(s.selected, ["a"], "no duplicates");
});

test("gridHTML: rows, header state, pager, count and action", () => {
    const s = grid.createState();
    s.selected = ["p1"];
    const rows = grid.rowsFrom([
        { ID: "p1", Name: "Mug", Type: "simple", Status: "active", skus: ["MUG-1"], variant_count: 1 },
        { ID: "p2", Name: "<b>Shirt</b>", Type: "simple", Status: "draft", skus: ["S", "M"], variant_count: 3 }
    ]);
    const html = grid.gridHTML(s, rows, 45, { prefix: "g", actionLabel: "Assign selected" });
    assert.match(html, /data-grid-row="p1" aria-label="Select Mug" checked>/);
    assert.match(html, /data-grid-row="p2" aria-label="Select &lt;b&gt;Shirt&lt;\/b&gt;">/);
    assert.match(html, /data-grid-page-toggle aria-label="Select all products on this page" data-indeterminate="1">/);
    assert.match(html, /<code class="admin-ref">S<\/code> <span class="admin-muted">\+2 more<\/span>/);
    // PR-2151b: the shared pager with numbered pages and Per page.
    assert.match(html, /<nav class="admin-pager" aria-label="Product pages">/);
    assert.match(html, /Products 1–20 of 45/);
    assert.match(html, /data-pager-page="0" disabled>Previous/);
    assert.match(html, /data-pager-page="3" aria-label="Page 3">3<\/button>/);
    assert.match(html, /data-pager-page="3">Last/);
    assert.match(html, /<select data-pager-size>/);
    assert.match(html, /<option value="20" selected>20<\/option>/);
    assert.match(html, /data-grid-count>1 selected<\/span>/);
    assert.match(html, /<button type="button" data-grid-action>Assign selected<\/button>/);
    const empty = grid.gridHTML(grid.createState(), [], 0, { prefix: "g", actionLabel: "Remove selected", danger: true, emptyText: "None here." });
    assert.match(empty, /None here\./);
    assert.match(empty, /data-grid-action class="admin-button-danger" disabled>Remove selected/);
    assert.match(grid.gridHTML(s, [], 0, { prefix: "g", actionLabel: "x", error: "Nope" }), /role="alert">Nope</);
});

test("runAll runs every id and returns the ones that failed", async () => {
    let running = 0;
    let peak = 0;
    const ids = Array.from({ length: 12 }, (_, i) => "p" + i);
    const failed = await grid.runAll(ids, async (id) => {
        running++;
        peak = Math.max(peak, running);
        await new Promise((r) => setImmediate(r));
        running--;
        if (id === "p3") return false;
        if (id === "p7") throw new Error("boom");
        return true;
    });
    assert.deepEqual(failed.sort(), ["p3", "p7"]);
    assert.ok(peak <= 5, "at most 5 at a time, got " + peak);
});

// A small fake DOM: the grid's controls by data attribute.
function fakeHost() {
    const host = { innerHTML: "", nodes: {} };
    host.querySelectorAll = (sel) => {
        const attr = sel.replace(/^\[|\]$/g, "");
        const re = new RegExp("<(input|button|select)[^>]*" + attr.replace(/[-]/g, "\\-") + "(?=[=\\s>])(?:=\"([^\"]*)\")?[^>]*>", "g");
        const out = [];
        let m;
        while ((m = re.exec(host.innerHTML))) {
            const key = attr + "|" + (m[2] || "") + "|" + out.length;
            const tag = m[0];
            const node = host.nodes[key] || { listeners: {} };
            node.tag = tag;
            node.checked = / checked/.test(tag);
            node.disabled = / disabled/.test(tag);
            node.value = (tag.match(/value="([^"]*)"/) || [])[1] || "";
            node.getAttribute = (n) => (tag.match(new RegExp(n + "=\"([^\"]*)\"")) || [])[1] || (new RegExp(n + "[ >]").test(tag) ? "" : null);
            node.addEventListener = (t, fn) => { node.listeners[t] = fn; };
            node.focus = () => {};
            host.nodes[key] = node;
            out.push(node);
        }
        return out;
    };
    host.querySelector = (sel) => host.querySelectorAll(sel.replace(/="[^"]*"/, ""))[0] || null;
    return host;
}

test("mount: filter, tick across pages, run the action", async () => {
    const calls = [];
    const pages = {
        0: [{ ID: "a", Name: "A" }, { ID: "b", Name: "B" }],
        20: [{ ID: "c", Name: "C" }]
    };
    const host = fakeHost();
    const timers = [];
    const acted = [];
    let doneWith = null;
    const ui = grid.mount({
        host,
        api: (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return Promise.resolve({ data: { products: pages[offset] || [], total: 21 } });
        },
        base: { category_id: "cat" },
        prefix: "t",
        actionLabel: "Remove selected",
        onAction: (id) => { acted.push(id); return Promise.resolve(id !== "c"); },
        onDone: (ok, failed) => { doneWith = [ok, failed]; },
        setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
        clearTimeout: () => {}
    });
    await new Promise((r) => setImmediate(r));
    assert.match(calls[0], /category_id=cat/);
    const rowA = host.querySelectorAll("[data-grid-row]")[0];
    rowA.checked = true;
    rowA.listeners.change();
    host.querySelectorAll("[data-pager-page]").find((b) => b.getAttribute("data-pager-page") === "2" && / aria-label="Page 2"/.test(b.tag)).listeners.click();
    await new Promise((r) => setImmediate(r));
    assert.match(calls[calls.length - 1], /offset=20/);
    const head = host.querySelector("[data-grid-page-toggle]");
    head.checked = true;
    head.listeners.change();
    assert.deepEqual(ui.state.selected, ["a", "c"], "page 1 tick kept on page 2");
    const name = host.querySelectorAll("[data-grid-filter]")[1];
    name.value = "mu";
    name.listeners.input();
    assert.equal(timers.length, 1);
    assert.equal(timers[0].ms, 300);
    assert.equal(calls.length, 2, "no request before the debounce");
    timers[0].fn();
    await new Promise((r) => setImmediate(r));
    assert.match(calls[calls.length - 1], /offset=0&.*&name=mu$/);
    host.querySelector("[data-grid-action]").listeners.click();
    for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
    assert.deepEqual(acted.sort(), ["a", "c"]);
    assert.deepEqual(doneWith, [1, 1]);
    assert.deepEqual(ui.state.selected, ["c"], "failed rows stay ticked");
    // PR-2151b: Per page on the shared pager reloads from the first page.
    const sizeBox = host.querySelector("[data-pager-size]");
    sizeBox.value = "50";
    sizeBox.listeners.change();
    await new Promise((r) => setImmediate(r));
    assert.match(calls[calls.length - 1], /offset=0&limit=50&/);
});

test("marked rows show their label and cannot be ticked (PR-1947)", async () => {
    const s = grid.createState();
    s.selected = ["p2"];
    const rows = grid.rowsFrom([
        { ID: "p1", Name: "Mug", Type: "simple" },
        { ID: "p2", Name: "Cup", Type: "simple" }
    ]);
    const marked = (id) => (id === "p1" ? "Added" : "");
    const html = grid.gridHTML(s, rows, 2, { prefix: "g", actionLabel: "Add selected", marked });
    assert.match(html, /data-grid-row="p1" aria-label="Select Mug" disabled>/);
    assert.match(html, /Mug <span class="badge badge-muted" data-grid-marked>Added<\/span>/);
    assert.match(html, /data-grid-row="p2" aria-label="Select Cup" checked>/);
    assert.doesNotMatch(html, /Cup <span/);
    assert.match(html, /data-grid-page-toggle aria-label="Select all products on this page" checked>/, "only selectable rows count");
    assert.deepEqual(grid.selectableIDs(rows, marked), ["p2"]);
    const allMarked = grid.gridHTML(grid.createState(), rows, 2, { prefix: "g", actionLabel: "x", marked: () => "Added" });
    assert.match(allMarked, /data-grid-page-toggle aria-label="Select all products on this page" disabled>/);

    // mount: the header ticks only unmarked rows; a row that becomes marked
    // is unticked on the next paint.
    const chosen = ["a"];
    const host = fakeHost();
    const ui = grid.mount({
        host,
        api: () => Promise.resolve({ data: { products: [{ ID: "a", Name: "A" }, { ID: "b", Name: "B" }], total: 2 } }),
        base: {},
        prefix: "m",
        actionLabel: "Add selected",
        marked: (id) => (chosen.indexOf(id) >= 0 ? "Added" : ""),
        onAction: () => Promise.resolve(true),
        setTimeout: () => 0,
        clearTimeout: () => {}
    });
    await new Promise((r) => setImmediate(r));
    const head = host.querySelector("[data-grid-page-toggle]");
    head.checked = true;
    head.listeners.change();
    assert.deepEqual(ui.state.selected, ["b"]);
    chosen.push("b");
    await ui.reload();
    assert.deepEqual(ui.state.selected, [], "newly marked row unticked");
});
