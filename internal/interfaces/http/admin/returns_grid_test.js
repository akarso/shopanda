"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/returns_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatMoney: (n, c) => (n / 100).toFixed(2) + " " + c, formatDate: (d) => "D:" + d };

function returns() {
    return [
        { id: "aaaabbbb-1111-2222-3333-444455556666", order_id: "11112222-0000-0000-0000-000000000000", customer_id: "c1", customer_email: "ala<x>@example.com", total_amount: 2500, currency: "EUR", status: "requested", created_at: "2026-03-01" },
        { id: "ccccdddd-1111-2222-3333-444455556666", order_id: "33334444-0000-0000-0000-000000000000", customer_id: "", customer_email: "guest@example.com", total_amount: 1200, currency: "PLN", status: "refunded", created_at: "2026-02-01" },
        { id: "eeeeffff-1111-2222-3333-444455556666", order_id: "55556666-0000", customer_id: "c3abcdef-0000", customer_email: "", status: "rejected", currency: "EUR", created_at: "2026-01-01" },
        { id: "99990000-1111", order_id: "77778888-0000", customer_id: "", customer_email: "", total_amount: 0, currency: "EUR", status: "approved", created_at: "2026-01-01" }
    ];
}

test("queryURL and toggleSort: newest first by default; a click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/returns?offset=0&limit=20&sort=-created_at");
    s.order = " 1111 ";
    s.customer = "a&b";
    s.status = "approved";
    s.offset = 40;
    grid.toggleSort(s);
    assert.equal(grid.queryURL(s), "/admin/returns?offset=0&limit=20&order=1111&customer=a%26b&status=approved&sort=created_at");
    grid.toggleSort(s);
    assert.match(grid.queryURL(s), /sort=-created_at$/);
    s.order = "1";
    s.customer = " b ";
    assert.doesNotMatch(grid.queryURL(s), /order=|customer=/, "text filters start at two characters");
});

test("stateQuery and stateFromQuery: the default view is no query; the customer search never enters it", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("order=1111&customer=ala%40example.com&status=received&sort=created_at&size=50&page=3"));
    assert.equal(s.order, "1111");
    assert.equal(s.customer, "", "the customer search is not read from the address");
    assert.equal(s.status, "received");
    assert.equal(s.desc, false);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?order=1111&status=received&sort=created_at&size=50&page=3");
    s.customer = "ala@example.com";
    assert.doesNotMatch(grid.stateQuery(s), /ala|customer/);
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-created_at"))), "");
    const bad = grid.stateFromQuery(q("status=open&sort=total&size=7&page=1.5"));
    assert.deepEqual(bad, grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("status=")).status, "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("order=%20ab%20"))), "?order=ab");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("order=%20"))), "");
});

test("gridHTML: short ids, order link, customer email or Guest, status, total, date", () => {
    const s = grid.createState();
    s.status = "requested";
    const html = grid.gridHTML(s, returns(), 45, view);
    assert.match(html, /<td title="aaaabbbb-1111-2222-3333-444455556666"><a href="\/admin\/sales\/returns\/aaaabbbb-1111-2222-3333-444455556666" data-link><code class="admin-ref">#aaaabbbb<\/code><\/a><\/td>/);
    assert.match(html, /<td title="11112222-0000-0000-0000-000000000000"><a href="\/admin\/orders\/11112222-0000-0000-0000-000000000000" data-link><code class="admin-ref">#11112222<\/code><\/a><\/td>/);
    assert.match(html, /<td><a href="\/admin\/customers\/c1" data-link>ala&lt;x&gt;@example\.com<\/a><\/td>/);
    assert.match(html, /<td><span class="admin-muted">Guest<\/span><div>guest@example\.com<\/div><\/td>/);
    assert.match(html, /data-link>#c3abcdef<\/a><\/td>/, "no email: the short account id");
    assert.match(html, /<td><span class="admin-muted">Guest<\/span><\/td>/, "a guest without email");
    assert.match(html, /<td class="num">25\.00 EUR<\/td>/);
    assert.equal((html.match(/<td class="num">0\.00 EUR<\/td>/g) || []).length, 2, "a missing total is zero");
    assert.match(html, /<td>D:2026-03-01<\/td>/);
    assert.match(html, /<td><span class="badge badge-[a-z]+">refunded<\/span><\/td>/);
    assert.match(html, /<th scope="col" aria-sort="descending"><button type="button" class="admin-sort-button" data-ret-sort>Date<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th>/);
    assert.match(html, /<option value="requested" selected>requested<\/option>/);
    assert.match(html, /<option value="">All<\/option>/);
    assert.match(html, /Returns 1–20 of 45/);
    assert.match(html, /aria-label="Return pages"/);
    assert.equal((html.match(/>View</g) || []).length, 4);
    s.offset = 20;
    assert.match(grid.gridHTML(s, returns(), 45, view), /Returns 21–40 of 45/);
    s.desc = false;
    assert.match(grid.gridHTML(s, [], 0, view), /aria-sort="ascending"><button type="button" class="admin-sort-button" data-ret-sort>Date<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(grid.gridHTML(s, [], 0, view), /colspan="7" class="admin-muted">No returns found\./);
    assert.match(grid.gridHTML(s, [], 0, { loading: true }), /colspan="7">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { error: "x<y" }), /colspan="7" role="alert">x&lt;y</);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: returns(), 20: [{ id: "77778888-0000", order_id: "o9", customer_id: "", total_amount: 100, currency: "EUR", status: "requested", created_at: "2025-01-01" }] },
        api: async (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { returns: fake.pages[offset] || [], total: 21 } };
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

test("mount: filters, status, sort, page and size reload from the server", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /#77778888/.test(host.innerHTML)));
    assert.match(fake.calls[1], /offset=20&limit=20/);
    fake.calls.length = 0;
    const status = host.querySelector('[data-ret-select="status"]');
    status.value = "refunded";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0], "/admin/returns?offset=0&limit=20&status=refunded&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const customer = host.querySelector('[data-ret-filter="customer"]');
    customer.value = "ala";
    customer.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2], "/admin/returns?offset=0&limit=20&customer=ala&status=refunded&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-ret-filter="customer"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    await waitFor(() => host.querySelector("[data-ret-sort]"));
    host.querySelector("[data-ret-sort]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4], /offset=0&.*sort=created_at$/);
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
    const input = host.querySelector('[data-ret-filter="order"]');
    input.value = "1";
    input.dispatchEvent({ type: "input" });
    input.value = "11";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1], /&order=11&/);
});

test("mount: reads the view from the query and reports it without the customer; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("order=1111&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0], /^\/admin\/returns\?offset=160&limit=20&order=1111&/);
    assert.match(fake.calls[1], /^\/admin\/returns\?offset=20&limit=20&order=1111&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?order=1111&page=2"]);
    await waitFor(() => host.querySelector('[data-ret-filter="customer"]'));
    const customer = host.querySelector('[data-ret-filter="customer"]');
    customer.value = "ala@example.com";
    customer.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?order=1111");
    assert.match(fake.calls[2], /customer=ala%40example\.com/);
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), formatMoney: view.formatMoney, formatDate: view.formatDate });
    assert.match(host.innerHTML, /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { returns: returns(), total: 4 } });
    assert.ok(await waitFor(() => /#aaaabbbb/.test(host.innerHTML)));
    pending[0].resolve({ data: { returns: [], total: 0 } });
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
    assert.ok(await waitFor(() => /role="alert">Failed to load returns\.</.test(host.innerHTML)));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load returns\.</.test(host.innerHTML) && pending.length === 6));
});

test("admin.js mounts the returns grid; the old client-side list is gone", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderReturnsGrid("), src.indexOf("function renderReturnDetail("));
    assert.match(render, /ShopandaReturnsGrid\.mount\(\{/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatMoney: formatMoney,\s+formatDate: formatDate/);
    assert.doesNotMatch(src, /normalizeReturns|admin\/returns\?offset=0&limit=50/);
});
