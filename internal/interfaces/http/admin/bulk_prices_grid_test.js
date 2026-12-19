"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/admin_pager.js");
require("./dist/product_grid_picker.js");
const edit = require("./dist/admin_edit_grid.js");
const grid = require("./dist/bulk_prices_grid.js");
const cfg = grid.config({ currency: "PLN" }, "1999 = 19.99");
const { installPickerDOM, waitFor, pagerButton } = require("./picker_fake_dom_helper.js");

function rows() {
    return [
        { variant_id: "v1", sku: "MUG", product_name: "Mug", variant_name: "Red", price: { amount: 1299 }, price_scope: "store" },
        { variant_id: "v2", sku: "CUP", product_name: "Cup", variant_name: "", price: null, global_fallback: { amount: 999 }, price_scope: "unset" },
        { variant_id: "v3", sku: "ZERO", product_name: "Free", variant_name: "", price: { amount: 0 }, price_scope: "global" }
    ];
}

test("edits remember the loaded value; blur rules restore empty and a stray 0", () => {
    const s = edit.createState(cfg);
    edit.setRows(s, rows(), 3, cfg);
    assert.deepEqual(s.loaded, { v1: "1299", v2: "", v3: "0" });
    edit.setValue(s, "v1", " 1299 ");
    assert.deepEqual(edit.changedIDs(s, cfg), [], "the loaded value is no change");
    assert.equal(edit.settleValue(s, "v1", "", grid.settle), "1299", "empty restores");
    assert.equal(edit.settleValue(s, "v1", "0", grid.settle), "1299", "0 over a non-zero price restores");
    assert.equal(edit.settleValue(s, "v2", "0", grid.settle), "0", "a real 0 on a row with no price");
    assert.equal(edit.settleValue(s, "v3", "00", grid.settle), "00", "0 over 0 is kept");
    assert.equal(edit.settleValue(s, "v1", "1500", grid.settle), "1500");
    assert.deepEqual(edit.changedIDs(s, cfg), ["v1", "v2", "v3"]);
    edit.undo(s, "v3");
    assert.deepEqual(grid.saveBody(s, { store_id: "s-1", currency: "PLN" }), {
        store_id: "s-1",
        currency: "PLN",
        prices: [{ variant_id: "v1", amount: 1500 }, { variant_id: "v2", amount: 0 }]
    });
    assert.equal(grid.saveBody(s, { currency: "PLN" }).store_id, "", "global scope sends an empty store");
    edit.setValue(s, "v2", "1.5");
    assert.equal(edit.markInvalid(s, cfg), 1);
    assert.equal(s.errors.v2, edit.INVALID_MESSAGE);
    assert.equal(edit.applyRefusal(s, { error: { details: { rows: [{ variant_id: "v1", message: "grouped products have no own price" }] } } }), 1);
    assert.equal(s.errors.v1, "grouped products have no own price");
    edit.discard(s);
    assert.deepEqual(edit.changedIDs(s, cfg), []);
    assert.deepEqual(s.errors, {});
});

test("queryURL asks for the page and filters", () => {
    const s = edit.createState(cfg);
    assert.equal(edit.queryURL(s, cfg), "/admin/prices?offset=0&limit=20");
    s.filters.sku = " mug ";
    s.filters.product = "red & blue";
    s.offset = 40;
    s.limit = 50;
    assert.equal(edit.queryURL(s, cfg), "/admin/prices?offset=40&limit=50&sku=mug&product=red%20%26%20blue");
});

test("gridHTML marks a changed row, shows the fallback and reads without write access", () => {
    const s = edit.createState(cfg);
    edit.setRows(s, rows(), 45, cfg);
    edit.setValue(s, "v1", "1500");
    const html = edit.gridHTML(s, cfg, { canWrite: true });
    assert.match(html, /<input type="text" inputmode="numeric" autocomplete="off" data-edit-input="v1" class="bulk-price-input is-dirty" aria-invalid="false" aria-label="Price for MUG" value="1500">/);
    assert.match(html, /data-edit-unsaved>Unsaved<\/span> <button type="button" class="secondary admin-icon-button" data-edit-undo="v1" aria-label="Undo price change for MUG"/);
    assert.match(html, /data-edit-input="v2" class="bulk-price-input" aria-invalid="false" aria-label="Price for CUP" value="" placeholder="999">/);
    assert.match(html, /Unset<\/span> <span class="settings-scope-note">Global fallback 999<\/span>/);
    assert.match(html, /Store override/);
    assert.match(html, /Variants 1–20 of 45/);
    assert.match(html, /Price in PLN, smallest unit \(1999 = 19\.99\)/);
    assert.match(html, /data-edit-savebar><span role="status" aria-live="polite" data-edit-count>1 unsaved change<\/span>/);
    const readOnly = edit.gridHTML(s, cfg, { canWrite: false });
    assert.match(readOnly, /value="1500" disabled>/);
    assert.doesNotMatch(readOnly, /data-edit-savebar/);
    assert.equal(edit.saveBarHTML(edit.createState(cfg), cfg), "", "no bar without changes");
});

function fakeAPI(pages) {
    const calls = [];
    const fake = {
        calls,
        saveResponse: { data: { saved: 1 } },
        holdGets: false,
        api: async (url, options) => {
            if (fake.holdGets && !(options && options.method)) {
                calls.push({ url, method: "GET", held: true });
                return new Promise(() => {});
            }
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "PUT") {
                return fake.saveResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { rows: pages[offset] || [], total: 25 } };
        }
    };
    return fake;
}

function mountGrid(fake) {
    installPickerDOM();
    const host = document.createElement("div");
    const timers = [];
    const ui = grid.mount({
        host,
        api: fake.api,
        scope: { store_id: "s-1", currency: "PLN" },
        canWrite: true,
        minorExample: "1999 = 19.99",
        setTimeout: (fn) => { timers.push(fn); return timers.length; },
        clearTimeout: () => {}
    });
    return { host, ui, timers };
}

function typeInto(host, vid, value) {
    const input = host.querySelector('[data-edit-input="' + vid + '"]');
    input.value = value;
    input.dispatchEvent({ type: "input" });
    return input;
}

function barText(host) {
    const count = host.querySelector("[data-edit-count]");
    return count ? count.innerHTML : "";
}

test("mount: edit, Escape, ask before paging, discard, then the next page", async () => {
    const fake = fakeAPI({ 0: rows(), 20: [{ variant_id: "v9", sku: "LAST", product_name: "Last", price: null, price_scope: "unset" }] });
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v1"]')));
    const input = typeInto(host, "v1", "1500");
    assert.equal(barText(host), "1 unsaved change");
    assert.match(input.getAttribute("class"), /is-dirty/);
    assert.ok(host.querySelector('[data-edit-undo="v1"]'));
    input.dispatchEvent({ type: "keydown", key: "Escape" });
    assert.equal(input.value, "1299", "Escape restores the loaded price");
    assert.equal(ui.changeCount(), 0);
    assert.equal(host.querySelector("[data-edit-savebar]").innerHTML, "");

    typeInto(host, "v2", "50");
    pagerButton(host, "Next").dispatchEvent({ type: "click" });
    assert.equal(fake.calls.length, 1, "no page request while changes are unsaved");
    assert.match(barText(host), /You have 1 unsaved change\. Save or discard them before you change the page\./);
    host.querySelector("[data-edit-stay]").dispatchEvent({ type: "click" });
    assert.equal(fake.calls.length, 1);
    assert.equal(barText(host), "1 unsaved change", "Stay keeps the edit");
    pagerButton(host, "Next").dispatchEvent({ type: "click" });
    host.querySelector("[data-edit-discard]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v9"]')));
    assert.match(fake.calls[1].url, /offset=20/);
    assert.equal(ui.changeCount(), 0);
});

test("mount: one Save sends only the changed rows; a refusal marks the rows and keeps the edits", async () => {
    const fake = fakeAPI({ 0: rows() });
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v1"]')));
    typeInto(host, "v1", "1500");
    const zero = typeInto(host, "v3", "");
    zero.dispatchEvent({ type: "blur" });
    assert.equal(zero.value, "0", "empty restores the loaded 0");
    typeInto(host, "v2", "10");

    fake.saveResponse = { error: { message: "1 price could not be saved; nothing was saved", details: { rows: [{ variant_id: "v2", message: "grouped products have no own price" }] } } };
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /grouped products have no own price/.test(host.querySelector('[data-edit-mark="v2"]').innerHTML)));
    const put = fake.calls.find((c) => c.method === "PUT");
    assert.equal(put.url, "/admin/prices/batch");
    assert.deepEqual(put.body, { store_id: "s-1", currency: "PLN", prices: [{ variant_id: "v1", amount: 1500 }, { variant_id: "v2", amount: 10 }] });
    assert.equal(ui.changeCount(), 2, "edits kept after a refusal");
    assert.match(host.querySelector("[data-edit-msg]").innerHTML, /nothing was saved/);

    fake.saveResponse = { data: { saved: 2 } };
    fake.holdGets = true;
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.filter((c) => c.method === "GET").length === 2), "reloads after saving");
    assert.equal(ui.changeCount(), 0, "saved edits are cleared before the reload returns");
});

test("mount: without changes, paging and filters load at once", async () => {
    const fake = fakeAPI({ 0: rows(), 20: [{ variant_id: "v9", sku: "LAST", product_name: "Last", price: null, price_scope: "unset" }] });
    const { host, timers } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v1"]')));
    pagerButton(host, "Next").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /offset=20/);
    await waitFor(() => host.querySelector('[data-edit-filter="product"]'));
    const product = host.querySelector('[data-edit-filter="product"]');
    product.value = "mug";
    product.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.match(fake.calls[2].url, /^\/admin\/prices\?offset=0&limit=20&product=mug$/);
    // PR-2151b: Per page on the shared pager, without changes, loads at once.
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.match(fake.calls[3].url, /^\/admin\/prices\?offset=0&limit=50&product=mug$/);
});

test("mount: an invalid price blocks Save; a filter change asks and Stay restores the filter", async () => {
    const fake = fakeAPI({ 0: rows() });
    const { host, timers } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-edit-input="v1"]')));
    typeInto(host, "v1", "12.5");
    host.querySelector("[data-edit-save]").dispatchEvent({ type: "click" });
    assert.equal(fake.calls.filter((c) => c.method === "PUT").length, 0);
    assert.match(host.querySelector('[data-edit-mark="v1"]').innerHTML, /Enter a whole number, 0 or more\./);
    assert.match(host.querySelector("[data-edit-msg]").innerHTML, /1 price is not a whole number, 0 or more\. Nothing was saved\./);

    const sku = host.querySelector('[data-edit-filter="sku"]');
    sku.value = "mu";
    sku.dispatchEvent({ type: "input" });
    timers[timers.length - 1]();
    assert.equal(fake.calls.length, 1, "no filter request while changes are unsaved");
    assert.match(barText(host), /before you filter the list/);
    host.querySelector("[data-edit-stay]").dispatchEvent({ type: "click" });
    assert.equal(host.querySelector('[data-edit-filter="sku"]').value, "", "Stay puts the filter back");

    // PR-2151b: Per page asks too, and Stay puts the size back.
    const size = host.querySelector("[data-pager-size]");
    size.value = "100";
    size.dispatchEvent({ type: "change" });
    assert.equal(fake.calls.length, 1, "no page size request while changes are unsaved");
    assert.match(barText(host), /before you change the page size/);
    host.querySelector("[data-edit-stay]").dispatchEvent({ type: "click" });
    assert.equal(host.querySelector("[data-pager-size]").value, "20", "Stay puts the page size back");
});

test("admin.js asks in the admin dialog before leaving with unsaved edits", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    assert.doesNotMatch(src, /window\.confirm/);
    assert.match(src, /function navigateTo\(path\) \{\s*withLeave\(function \(\) \{\s*history\.pushState\(null, "", path\);\s*handleRoute\(\);/);
    const leave = src.slice(src.indexOf("function withLeave(go, stay) {"), src.indexOf("var routedURL"));
    assert.match(leave, /if \(!hasPendingEdits\(\)\) \{\s*go\(\);\s*return;/, "no edits: navigate at once");
    assert.match(leave, /confirmAdmin\(LEAVE_MESSAGE, \{ confirmLabel: "Leave without saving", cancelLabel: "Stay", danger: true \}\)/);
    assert.match(leave, /content\._leaveGuard = null;\s*\}\s*go\(\);\s*\} else if \(stay\) \{\s*stay\(\);/);
    assert.match(src, /withLeave\(handleRoute, function \(\) \{\s*history\.pushState\(null, "", routedURL\);/);
    assert.match(src, /window\.addEventListener\("beforeunload", function \(e\) \{\s*if \(hasPendingEdits\(\)\)/);
    assert.match(src, /\}, function \(\) \{\s*storeSelect\.value = adminScope\.store_id \|\| "";/);
    assert.match(src, /withLeave\(apply, function \(\) \{\s*select\.value = adminScope\[key\] \|\| "";/);
    assert.match(src, /content\._leaveGuard = null;\s*routedURL = location\.pathname/);
    const render = src.slice(src.indexOf("function renderBulkPricesGrid("), src.indexOf("function adminQueryParam("));
    assert.match(render, /container\._leaveGuard = function \(\) \{\s*return grid\.changeCount\(\) > 0;/);
    assert.doesNotMatch(render, /variants\/" \+ encodeURIComponent\(variantID\) \+ "\/price"/, "no per-row price request");
});
