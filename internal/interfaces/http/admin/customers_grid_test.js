"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/admin_pager.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
const form = require("./dist/batch_change_form.js");
const grid = require("./dist/customers_grid.js");
const { installPickerDOM, waitFor, pagerButton } = require("./picker_fake_dom_helper.js");

function customers() {
    return [
        { id: "c1", email: "ada@example.com", first_name: "Ada", last_name: "Lovelace", role: "customer", status: "active", email_verified_at: "2026-01-02T00:00:00Z", created_at: "2026-03-01T10:00:00Z" },
        { id: "c2", email: "bob@example.com", first_name: "", last_name: "", role: "customer", status: "disabled", created_at: "2026-02-01T10:00:00Z" },
        { id: "m1", email: "max@example.com", first_name: "Max", last_name: "", role: "manager", status: "active", created_at: "2026-01-01T10:00:00Z" }
    ];
}

test("shared form: select options with labels, boolean labels, collect only ticked", () => {
    const rows = form.rowsHTML(grid.FIELDS);
    assert.match(rows, /<option value="disabled">Disabled<\/option>/);
    assert.doesNotMatch(rows, /\(empty\)/, "status is required");
    assert.match(rows, /<option value="true">Verified<\/option><option value="false">Not verified<\/option>/);
    assert.match(form.rowsHTML([{ code: "eco", type: "boolean" }]), /<option value="true">Yes<\/option><option value="false">No<\/option>/);
    assert.deepEqual(form.collect(grid.FIELDS, { status: { change: true, value: "disabled" }, email_verified: { change: false, value: "true" } }),
        { ok: true, values: { status: "disabled" }, count: 1 });
});

test("buildChanges needs a ticked field and reads booleans", () => {
    assert.equal(grid.buildChanges({}).ok, false);
    assert.deepEqual(grid.buildChanges({ email_verified: { change: true, value: "false" } }), { ok: true, changes: { email_verified: false } });
});

test("queryURL and sortBy: newest first by default, a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/customers?offset=0&limit=20&sort=-created_at");
    s.name = " ada ";
    s.email = "a&b";
    s.offset = 40;
    grid.sortBy(s, "status");
    assert.equal(grid.queryURL(s), "/admin/customers?offset=0&limit=20&name=ada&email=a%26b&sort=status");
    grid.sortBy(s, "status");
    assert.equal(grid.queryURL(s), "/admin/customers?offset=0&limit=20&name=ada&email=a%26b&sort=-status");
    const t = grid.createState();
    grid.sortBy(t, "status");
    grid.sortBy(t, "created_at");
    assert.match(grid.queryURL(t), /sort=created_at$/, "a new column sorts ascending");
});

test("gridHTML: admin rows cannot be ticked; read-only has no ticks; sort header state", () => {
    const s = grid.createState();
    s.selected = ["c2"];
    const html = grid.gridHTML(s, customers(), 45, { canWrite: true });
    assert.match(html, /data-cust-row="m1" aria-label="Select Max" disabled>/);
    assert.match(html, /Admin user/);
    assert.match(html, /data-cust-row="c2" aria-label="Select bob@example.com" checked>/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-cust-sort="created_at">Created<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /data-cust-page-toggle aria-label="Select all customers on this page" data-indeterminate="1">/);
    assert.match(html, /Customers 1–20 of 45/);
    assert.match(html, /1 selected/);
    assert.deepEqual(grid.selectableIDs(customers()), ["c1", "c2"]);
    const ro = grid.gridHTML(s, customers(), 3, { canWrite: false });
    assert.doesNotMatch(ro, /data-cust-row|data-cust-open|data-cust-page-toggle/);
    assert.match(ro, /<td>Pending<\/td>/);
});

test("refusalText names customers by email; doneText counts unchanged", () => {
    const text = grid.refusalText({ error: { message: "1 customer could not be changed; nothing was changed", details: { rows: [{ customer_id: "m1", message: "admin accounts are changed under Admin users" }, { customer_id: "zz", message: "customer not found" }] } } }, { m1: "max@example.com" });
    assert.equal(text, "1 customer could not be changed; nothing was changed max@example.com: admin accounts are changed under Admin users; zz: customer not found.");
    assert.equal(grid.doneText({ changed: 1, unchanged: 0 }), "Changed 1 customer.");
    assert.equal(grid.doneText({ changed: 2, unchanged: 3 }), "Changed 2 customers. 3 already had that setting.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { changed: 2, unchanged: 0, changed_customer_ids: ["c1", "c2"] } },
        pages: { 0: customers(), 20: [{ id: "c9", email: "z@example.com", role: "customer", status: "active", created_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { customers: fake.pages[offset] || [], total: 21 } };
        }
    };
    return fake;
}

function mountGrid(fake, confirm) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: fake.api, canWrite: true, confirm, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} });
    return { host, ui };
}

function tick(host, id) {
    const box = host.querySelector('[data-cust-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function fillForm(host, code, value) {
    const change = host.querySelector('[data-batch-change="' + code + '"]');
    change.checked = true;
    change.dispatchEvent({ type: "change" });
    host.querySelector('[data-batch-value="' + code + '"]').value = value;
}

test("mount: ticks stay across pages; disabling asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, (msg, o) => { asked.push([msg, o]); return Promise.resolve(answer); });
    assert.ok(await waitFor(() => host.querySelector('[data-cust-row="c1"]')));
    tick(host, "c1");
    pagerButton(host, "Next").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-cust-row="c9"]')));
    tick(host, "c9");
    assert.deepEqual(ui.state.selected, ["c1", "c9"]);
    assert.match(host.querySelector("[data-cust-count]").innerHTML, /2 selected/);

    host.querySelector("[data-cust-open]").dispatchEvent({ type: "click" });
    const value = host.querySelector('[data-batch-value="status"]');
    assert.equal(value.disabled, true, "the value waits for Change");
    fillForm(host, "status", "disabled");
    assert.equal(value.disabled, false);
    const formEl = host.querySelector("[data-cust-form]");
    formEl.dispatchEvent({ type: "submit", preventDefault() {} });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.match(asked[0][0], /Disable 2 customers\? They are signed out at once\./);
    assert.equal(asked[0][1].danger, true);
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    formEl.dispatchEvent({ type: "submit", preventDefault() {} });
    assert.ok(await waitFor(() => fake.calls.some((c) => c.method === "POST")));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/customers/batch");
    assert.deepEqual(post.body, { customer_ids: ["c1", "c9"], changes: { status: "disabled" } });
    assert.ok(await waitFor(() => /Changed 2 customers\./.test(host.querySelector("[data-cust-msg]").innerHTML)));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(host.querySelector("[data-cust-form]"), null, "the form closes");
});

test("mount: a refusal keeps the selection and names the customer; verifying does not ask", async () => {
    const fake = fakeAPI();
    let asked = 0;
    const { host, ui } = mountGrid(fake, () => { asked++; return Promise.resolve(true); });
    assert.ok(await waitFor(() => host.querySelector('[data-cust-row="c1"]')));
    tick(host, "c1");
    host.querySelector("[data-cust-open]").dispatchEvent({ type: "click" });
    host.querySelector("[data-cust-form]").dispatchEvent({ type: "submit", preventDefault() {} });
    assert.match(host.querySelector("[data-cust-msg]").innerHTML, /Tick &quot;Change&quot;|Tick "Change"/);
    fillForm(host, "email_verified", "true");
    fake.postResponse = { error: { message: "1 customer could not be changed; nothing was changed", details: { rows: [{ customer_id: "c1", message: "customer not found" }] } } };
    host.querySelector("[data-cust-form]").dispatchEvent({ type: "submit", preventDefault() {} });
    assert.ok(await waitFor(() => /ada@example\.com: customer not found/.test(host.querySelector("[data-cust-msg]").innerHTML)));
    assert.equal(asked, 0);
    assert.deepEqual(ui.state.selected, ["c1"]);
    assert.equal(host.querySelector("[data-cust-submit]").disabled, false, "Apply works again");

    const head = host.querySelector("[data-cust-page-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["c1", "c2"], "the page toggle skips admin rows");
    host.querySelector("[data-cust-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    assert.equal(host.querySelector("[data-cust-form]"), null, "no selection closes the form");
});

test("mount: filters and sort reload from the first page", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => pagerButton(host, "Next")));
    pagerButton(host, "Next").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-cust-row="c9"]')));
    fake.calls.length = 1;
    const email = host.querySelector('[data-cust-filter="email"]');
    email.value = "ada";
    email.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /^\/admin\/customers\?offset=0&limit=20&email=ada&sort=-created_at$/);
    await waitFor(() => host.querySelector('[data-cust-sort="email_verified_at"]'));
    host.querySelector('[data-cust-sort="email_verified_at"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.match(fake.calls[2].url, /sort=email_verified_at$/);
    // PR-2151b: Per page on the shared pager reloads from the first page.
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.match(fake.calls[3].url, /^\/admin\/customers\?offset=0&limit=50&/);
});

test("mount: an emptied last page steps back; a late answer to an older request is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve) => pending.push(resolve)), canWrite: true });
    ui.reload();
    pending[1]({ data: { customers: customers(), total: 3 } });
    assert.ok(await waitFor(() => host.querySelector('[data-cust-row="c1"]')));
    pending[0]({ data: { customers: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-cust-row="c1"]'), "the older answer does not replace the page");

    ui.state.offset = 20;
    ui.reload();
    pending[2]({ data: { customers: [], total: 3 } });
    assert.ok(await waitFor(() => pending.length === 4));
    assert.equal(ui.state.offset, 0);
});

test("admin.js mounts the customers grid", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderCustomersGrid("), src.indexOf("function renderUsersRolesPage("));
    assert.match(render, /ShopandaCustomersGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("customers\.write"\)/);
    assert.match(render, /confirm: confirmAdmin/);
});
