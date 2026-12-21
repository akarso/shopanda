"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/orders_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatMoney: (n, c) => (n / 100).toFixed(2) + " " + c, formatDate: (d) => "D:" + d };

function orders() {
    return [
        { id: "aaaabbbb-1111-2222-3333-444455556666", customer_id: "c1", customer_name: "Ala <Nowak>", customer_email: "ala@example.com", contact_email: "", grand_total: 2500, total_amount: 1500, currency: "EUR", status: "paid", payment_status: "completed", created_at: "2026-03-01" },
        { id: "ccccdddd-1111-2222-3333-444455556666", customer_id: "", contact_email: "guest@example.com", grand_total: 1200, currency: "EUR", status: "pending", payment_status: "", created_at: "2026-02-01" },
        { id: "eeeeffff-1111-2222-3333-444455556666", customer_id: "c2", customer_name: "", customer_email: "", contact_email: "c@example.com", grand_total: 900, currency: "PLN", status: "cancelled", payment_status: "refunded", created_at: "2026-01-01" },
        { id: "99990000-1111-2222-3333-444455556666", customer_id: "c3abcdef-0000", customer_name: "", customer_email: "", grand_total: 0, currency: "EUR", status: "failed", payment_status: "failed", created_at: "2026-01-01" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/orders?offset=0&limit=20&sort=-created_at");
    s.order = " aaaa ";
    s.customer = "a&b";
    s.status = "paid";
    s.payment = "completed";
    s.offset = 40;
    grid.sortBy(s, "total");
    assert.equal(grid.queryURL(s), "/admin/orders?offset=0&limit=20&order=aaaa&customer=a%26b&status=paid&payment_status=completed&sort=total");
    grid.sortBy(s, "total");
    assert.match(grid.queryURL(s), /sort=-total$/);
    grid.sortBy(s, "status");
    assert.match(grid.queryURL(s), /sort=status$/, "a new column sorts ascending");
    grid.sortBy(s, "total");
    assert.match(grid.queryURL(s), /sort=total$/, "from an ascending column too");
    s.order = "a";
    s.customer = " b ";
    assert.doesNotMatch(grid.queryURL(s), /order=|customer=/, "text filters start at two characters");
});

test("stateQuery and stateFromQuery: the default view is no query; the customer search never enters it", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("order=aaaa&customer=ala%40example.com&status=paid&payment=refunded&sort=total&size=50&page=3"));
    assert.equal(s.order, "aaaa");
    assert.equal(s.customer, "", "the customer search is not read from the address");
    assert.equal(s.status, "paid");
    assert.equal(s.payment, "refunded");
    assert.equal(s.sort, "total");
    assert.equal(s.desc, false);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?order=aaaa&status=paid&payment=refunded&sort=total&size=50&page=3");
    s.customer = "ala@example.com";
    assert.doesNotMatch(grid.stateQuery(s), /ala|customer/);
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-status"))), "?sort=-status");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=created_at"))), "?sort=created_at");
    const bad = grid.stateFromQuery(q("status=gone&payment=paid&sort=email&size=7&page=1.5"));
    assert.deepEqual(bad, grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--total")).sort, "created_at");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("order=%20"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("order=%20ab%20"))), "?order=ab");
});

test("gridHTML: short id, customer, grand total, status and payment badges, date", () => {
    const s = grid.createState();
    s.status = "paid";
    const html = grid.gridHTML(s, orders(), 45, view);
    assert.match(html, /<td title="aaaabbbb-1111-2222-3333-444455556666"><a href="\/admin\/orders\/aaaabbbb-1111-2222-3333-444455556666" data-link><code class="admin-ref">#aaaabbbb<\/code><\/a><\/td>/);
    assert.match(html, /<a href="\/admin\/customers\/c1" data-link>Ala &lt;Nowak&gt;<\/a><div class="admin-muted">ala@example\.com<\/div>/);
    assert.match(html, /<span class="admin-muted">Guest<\/span><div>guest@example\.com<\/div>/);
    assert.match(html, /data-link>c@example\.com<\/a><\/td>/, "no name: the email links to the account");
    assert.match(html, /data-link>#c3abcdef<\/a><\/td>/, "no name or email: the short account id");
    assert.match(html, /<td class="num">25\.00 EUR<\/td>/);
    assert.match(html, /<td class="num">0\.00 EUR<\/td>/);
    assert.match(html, /<td>D:2026-03-01<\/td>/);
    assert.match(html, /<td><span class="badge badge-success">completed<\/span><\/td>/);
    assert.match(html, /<td><span class="admin-muted">—<\/span><\/td>/, "no payment yet");
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-ord-sort="created_at">Date<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /class="num" aria-sort="none"><button type="button" class="admin-sort-button" data-ord-sort="total">Total</);
    assert.match(html, /<option value="paid" selected>paid<\/option>/);
    assert.match(html, /Orders 1–20 of 45/);
    s.offset = 20;
    assert.match(grid.gridHTML(s, orders(), 45, view), /Orders 21–40 of 45/);
    assert.equal((html.match(/>View</g) || []).length, 4);
    assert.match(grid.gridHTML(s, [], 0, view), /colspan="7" class="admin-muted">No orders found\./);
    assert.match(grid.gridHTML(s, [], 0, { loading: true }), /colspan="7">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { error: "x<y" }), /colspan="7" role="alert">x&lt;y</);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: orders(), 20: [{ id: "77778888-0000", customer_id: "", grand_total: 100, currency: "EUR", status: "pending", created_at: "2025-01-01" }] },
        api: async (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { orders: fake.pages[offset] || [], total: 21 } };
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount(Object.assign({ host, api: fake.api, formatMoney: view.formatMoney, formatDate: view.formatDate, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, ui };
}

test("mount: filters, selects, sort, page and size reload from the server", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /#77778888/.test(host.innerHTML)));
    assert.match(fake.calls[1], /offset=20&limit=20/);
    fake.calls.length = 0;
    const status = host.querySelector('[data-ord-select="status"]');
    status.value = "paid";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0], "/admin/orders?offset=0&limit=20&status=paid&sort=-created_at");
    await waitFor(() => host.querySelector('[data-ord-select="payment"]'));
    const pay = host.querySelector('[data-ord-select="payment"]');
    pay.value = "refunded";
    pay.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.equal(fake.calls[1], "/admin/orders?offset=0&limit=20&status=paid&payment_status=refunded&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    const customer = host.querySelector('[data-ord-filter="customer"]');
    customer.value = "ala";
    customer.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.equal(fake.calls[3], "/admin/orders?offset=0&limit=20&customer=ala&status=paid&payment_status=refunded&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-ord-filter="customer"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-ord-sort="status"]'));
    host.querySelector('[data-ord-sort="status"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4], /sort=status$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.match(fake.calls[5], /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector('[data-ord-filter="order"]');
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "aa";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1], /&order=aa&/);
});

test("mount: reads the view from the query and reports it without the customer; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("order=aaaa&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0], /^\/admin\/orders\?offset=160&limit=20&order=aaaa&/);
    assert.match(fake.calls[1], /^\/admin\/orders\?offset=20&limit=20&order=aaaa&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?order=aaaa&page=2"]);
    await waitFor(() => host.querySelector('[data-ord-filter="customer"]'));
    const customer = host.querySelector('[data-ord-filter="customer"]');
    customer.value = "ala@example.com";
    customer.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?order=aaaa");
    assert.match(fake.calls[2], /customer=ala%40example\.com/);
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), formatMoney: view.formatMoney, formatDate: view.formatDate });
    assert.match(host.innerHTML, /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { orders: orders(), total: 4 } });
    assert.ok(await waitFor(() => /#aaaabbbb/.test(host.innerHTML)));
    pending[0].resolve({ data: { orders: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /#aaaabbbb/, "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have orders access\./.test(host.innerHTML)));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(host.innerHTML)));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load orders\.</.test(host.innerHTML)));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load orders\.</.test(host.innerHTML) && pending.length === 6));
});

test("admin.js mounts the orders grid; the old client-side list is gone", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderOrdersGrid("), src.indexOf("function normalizeCustomerGroup("));
    assert.match(render, /ShopandaOrdersGrid\.mount\(\{/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatMoney: formatMoney,\s+formatDate: formatDate/);
    assert.doesNotMatch(src, /orders-status-filter|derivePaymentStatus|normalizeOrders/);
});
