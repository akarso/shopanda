"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/admin_pager.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/stock_rules_admin_ui.js");
const edit = require("./dist/admin_edit_grid.js");
const grid = require("./dist/inventory_grid.js");
const { installPickerDOM, waitFor, pagerButton } = require("./picker_fake_dom_helper.js");

const cfg = grid.config();

function rows() {
    return [
        { variant_id: "v1", sku: "MUG", product_name: "Mug", variant_name: "Red", quantity: 12, reserved: 2, available: 10, status: "in_stock" },
        { variant_id: "v2", sku: "CUP", product_name: "Cup", variant_name: "", quantity: 0, reserved: 0, available: 0, status: "out" },
        { variant_id: "v3", sku: "OWED", product_name: "Owed", variant_name: "", quantity: -3, reserved: 0, available: -3, status: "backorder" }
    ];
}

test("on hand edits: empty restores, 0 is a real value, the body carries the loaded on hand", () => {
    const s = edit.createState(cfg);
    edit.setRows(s, rows(), 3, cfg);
    assert.deepEqual(s.loaded, { v1: "12", v2: "0", v3: "-3" });
    assert.equal(edit.settleValue(s, "v1", "", cfg.settle), "12", "empty restores");
    assert.equal(edit.settleValue(s, "v1", "0", cfg.settle), "0", "sold out is a real 0");
    edit.setValue(s, "v3", "5");
    assert.deepEqual(grid.saveBody(s, edit.changedIDs(s, cfg)), {
        items: [{ variant_id: "v1", on_hand: 0, expected_on_hand: 12 }, { variant_id: "v3", on_hand: 5, expected_on_hand: -3 }]
    });
    edit.setValue(s, "v2", "-1");
    assert.equal(edit.markInvalid(s, cfg), 1, "a negative entry is refused");
    assert.equal(s.errors.v2, edit.INVALID_MESSAGE);
});

test("applyConflict takes the current on hand as loaded and keeps the edit", () => {
    const s = edit.createState(cfg);
    edit.setRows(s, rows(), 3, cfg);
    edit.setValue(s, "v1", "20");
    edit.setValue(s, "v2", "4");
    edit.setValue(s, "v3", "2");
    const n = grid.applyConflict(s, { error: { details: { rows: [
        { variant_id: "v1", message: "on hand changed to 11 since the page was loaded", current_on_hand: 11 },
        { variant_id: "v2", message: "on hand changed to 4 since the page was loaded", current_on_hand: 4 },
        { variant_id: "v3", message: "dynamic bundles have no own stock" },
        { variant_id: "v9", message: "variant not found", current_on_hand: 1 }
    ] } } });
    assert.equal(n, 4);
    assert.equal(s.loaded.v3, "-3", "a refusal without a current on hand keeps the loaded value");
    assert.equal(s.loaded.v1, "11");
    assert.equal(s.edits.v1, "20", "the edit is kept");
    assert.equal(s.errors.v1, "on hand changed to 11 since the page was loaded");
    assert.deepEqual(edit.changedIDs(s, cfg), ["v1", "v3"], "an edit equal to the current on hand is no change");
    assert.equal(s.loaded.v9, undefined, "a row not on the page is not added");
    assert.deepEqual(grid.saveBody(s, ["v1"]).items, [{ variant_id: "v1", on_hand: 20, expected_on_hand: 11 }]);
    assert.equal(grid.applyConflict(s, { error: { message: "x" } }), 0);
});

test("queryURL carries filters, status and sort; headers show the sort", () => {
    const s = edit.createState(cfg);
    assert.equal(edit.queryURL(s, cfg), "/admin/inventory?offset=0&limit=20&sort=sku");
    s.filters.sku = " mug ";
    s.filters.product = "red & blue";
    s.filters.status = "low";
    s.sort = "available";
    s.desc = true;
    assert.equal(edit.queryURL(s, cfg), "/admin/inventory?offset=0&limit=20&sku=mug&product=red%20%26%20blue&status=low&sort=-available");
    edit.setRows(s, rows(), 3, cfg);
    const html = edit.gridHTML(s, cfg, { canWrite: true });
    assert.match(html, /<th scope="col" aria-sort="descending"><button type="button" class="admin-sort-button" data-edit-sort="available">Available<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th>/);
    assert.match(html, /<th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-edit-sort="sku">SKU<\/button><\/th>/);
    assert.match(html, /<option value="low" selected>Low stock<\/option>/);
    assert.match(html, /aria-label="On hand for MUG" value="12">/);
    assert.match(html, /<span class="badge badge-danger">backorder<\/span>/);
    assert.match(html, /-3 \(owed\)/);
    assert.match(html, /out of stock/);
    assert.match(html, /Variants 1–3 of 3/);
    assert.doesNotMatch(edit.gridHTML(s, cfg, { canWrite: false }), /data-edit-savebar/);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        saveResponses: [],
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "PUT") {
                return fake.saveResponses.shift();
            }
            return { data: { items: rows(), total: 3, low_stock_threshold: 10 } };
        }
    };
    return fake;
}

function mountGrid(fake) {
    installPickerDOM();
    const host = document.createElement("div");
    const thresholds = [];
    const ui = grid.mount({
        host,
        api: fake.api,
        canWrite: true,
        onThreshold: (n) => thresholds.push(n),
        setTimeout: (fn) => { fn(); return 1; },
        clearTimeout: () => {}
    });
    return { host, ui, thresholds };
}

test("mount: a conflict names the row; a second Save overwrites with the new expected on hand", async () => {
    const fake = fakeAPI();
    const { host, ui, thresholds } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v1"]')));
    assert.deepEqual(thresholds, [10]);
    const input = host.querySelector('[data-edit-input="v1"]');
    input.value = "20";
    input.dispatchEvent({ type: "input" });
    fake.saveResponses.push({ error: { code: "conflict", message: "1 stock change could not be saved; nothing was saved", details: { rows: [{ variant_id: "v1", message: "on hand changed to 11 since the page was loaded", current_on_hand: 11 }] } } });
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /on hand changed to 11/.test(host.querySelector('[data-edit-mark="v1"]').innerHTML)));
    assert.deepEqual(fake.calls[1].body, { items: [{ variant_id: "v1", on_hand: 20, expected_on_hand: 12 }] });
    assert.equal(fake.calls[1].url, "/admin/inventory/batch");
    assert.equal(host.querySelector('[data-edit-input="v1"]').value, "20", "the edit stays in the input");
    assert.equal(ui.changeCount(), 1);

    fake.saveResponses.push({ data: { saved: 1 } });
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4), "reloads after saving");
    assert.deepEqual(fake.calls[2].body, { items: [{ variant_id: "v1", on_hand: 20, expected_on_hand: 11 }] });
    assert.ok(await waitFor(() => /Saved 1 stock quantity\./.test(host.querySelector("[data-edit-msg]").innerHTML)));
});

test("mount: sorting and the status filter load at once without changes and ask with them", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-edit-sort="sku"]')));
    host.querySelector('[data-edit-sort="sku"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /sort=-sku$/, "sorting by the sorted column reverses it");
    await waitFor(() => host.querySelector('[data-edit-sort="on_hand"]'));
    host.querySelector('[data-edit-sort="on_hand"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.match(fake.calls[2].url, /sort=on_hand$/, "a new column sorts ascending");

    await waitFor(() => host.querySelector('[data-edit-input="v2"]'));
    const input = host.querySelector('[data-edit-input="v2"]');
    input.value = "3";
    input.dispatchEvent({ type: "input" });
    const status = host.querySelector('[data-edit-select="status"]');
    status.value = "out";
    status.dispatchEvent({ type: "change" });
    assert.equal(fake.calls.length, 3, "no request while changes are unsaved");
    host.querySelector("[data-edit-stay]").dispatchEvent({ type: "click" });
    assert.equal(status.value, "", "Stay puts the status filter back");
    host.querySelector('[data-edit-sort="sku"]').dispatchEvent({ type: "click" });
    host.querySelector("[data-edit-discard]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.match(fake.calls[3].url, /sort=sku$/);
});

test("mount: a page without items is an error; an emptied last page steps back", async () => {
    installPickerDOM();
    const calls = [];
    const host = document.createElement("div");
    grid.mount({ host, api: async (url) => { calls.push(url); return { data: {} }; }, canWrite: true });
    assert.ok(await waitFor(() => /Failed to load inventory\./.test(host.innerHTML)));

    const pages = { 0: rows(), 20: [] };
    const back = document.createElement("div");
    const ui = grid.mount({
        host: back,
        api: async (url) => { calls.push(url); return { data: { items: pages[Number(url.match(/offset=(\d+)/)[1])], total: 21 } }; },
        canWrite: true
    });
    assert.ok(await waitFor(() => pagerButton(back, "Next")));
    ui.state.offset = 20;
    ui.reload();
    assert.ok(await waitFor(() => ui.state.offset === 0 && back.querySelector('[data-edit-input="v1"]')));
    assert.match(calls[calls.length - 1], /offset=0/);
});

test("mount: a late answer to an older request is dropped; Save runs once while pending", async () => {
    installPickerDOM();
    const host = document.createElement("div");
    const pending = [];
    let puts = 0;
    const ui = grid.mount({
        host,
        api: (url, options) => {
            if (options && options.method === "PUT") {
                puts++;
                return new Promise(() => {});
            }
            return new Promise((resolve) => pending.push(resolve));
        },
        canWrite: true
    });
    ui.reload();
    pending[1]({ data: { items: rows(), total: 3 } });
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v1"]')));
    pending[0]({ data: { items: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-edit-input="v1"]'), "the older answer does not replace the page");
    const input = host.querySelector('[data-edit-input="v1"]');
    input.value = "7";
    input.dispatchEvent({ type: "input" });
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    assert.equal(puts, 1);
});

test("admin.js mounts the grid with a leave guard and has no per-row Save", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderInventoryGrid("), src.indexOf("// renderBulkPricesGrid mounts"));
    assert.match(render, /ShopandaInventoryGrid\.mount\(/);
    assert.match(render, /container\._leaveGuard = function \(\) \{\s*return grid\.changeCount\(\) > 0;/);
    assert.doesNotMatch(render, /\/admin\/inventory\/" \+ encodeURIComponent/, "no per-row stock request");
    assert.doesNotMatch(render, /window\.alert/);
});

test("untracked rows (PR-1982b/c): a Not tracked filter and a badge linking to the product", () => {
    assert.deepEqual(grid.STATUS_OPTIONS[grid.STATUS_OPTIONS.length - 1], ["untracked", "Not tracked"]);
    const html = grid.statusHTML("untracked", "p 1");
    assert.match(html, /^<a href="\/admin\/products\/p%201" data-link><span class="badge" title="[^"]*kept for when tracking is turned back on\.">not tracked<\/span><\/a>$/);
    assert.equal(grid.statusHTML("untracked", ""), grid.statusHTML("untracked"), "no product id: no link");
    assert.doesNotMatch(grid.statusHTML("untracked"), /<a /);
    const cells = cfg.cellsHTML({ variant_id: "v9", product_id: "p9", sku: "FREE", quantity: 3, reserved: 0, available: 3, status: "untracked" }, "<input>");
    assert.match(cells[6], /href="\/admin\/products\/p9"/);
    assert.equal(cells[3], '<td class="num"><input></td>', "on hand stays editable");
    assert.doesNotMatch(grid.statusHTML("low", "p9"), /href/);
});
