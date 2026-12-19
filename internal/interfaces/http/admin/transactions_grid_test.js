"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/transactions_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatMoney: (n, c) => (n / 100).toFixed(2) + " " + c, formatDate: (d) => "D:" + d };

function payments() {
    return [
        { id: "aaaabbbb-1111-2222-3333-444455556666", order_id: "11112222-0000-0000-0000-000000000000", method: "stripe", status: "completed", amount: 2500, currency: "EUR", provider_ref: "pi_<1>", created_at: "2026-03-01" },
        { id: "ccccdddd-1111", order_id: "33334444-0000", method: "manual", status: "pending", amount: 900, currency: "PLN", provider_ref: "", created_at: "2026-02-01" },
        { id: "eeeeffff-1111", order_id: "55556666-0000", method: "acme<x>", status: "refunded", currency: "EUR", created_at: "2026-01-01" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/payments?offset=0&limit=20&sort=-created_at");
    s.order = " 1111 ";
    s.ref = "pi&x";
    s.method = "stripe";
    s.status = "completed";
    s.offset = 40;
    grid.sortBy(s, "amount");
    assert.equal(grid.queryURL(s), "/admin/payments?offset=0&limit=20&order=1111&provider_ref=pi%26x&method=stripe&status=completed&sort=amount");
    grid.sortBy(s, "amount");
    assert.match(grid.queryURL(s), /sort=-amount$/);
    grid.sortBy(s, "created_at");
    assert.match(grid.queryURL(s), /sort=created_at$/, "a new column sorts ascending");
    grid.sortBy(s, "amount");
    assert.match(grid.queryURL(s), /sort=amount$/, "from an ascending column too");
    s.order = "1";
    s.ref = " p ";
    s.method = "s";
    assert.doesNotMatch(grid.queryURL(s), /order=|provider_ref=|method=/, "text filters start at two characters");
});

test("stateQuery and stateFromQuery: the default view is no query; the whole view round-trips", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("order=1111&ref=pi_1&method=stripe&status=refunded&sort=amount&size=50&page=3"));
    assert.equal(s.order, "1111");
    assert.equal(s.ref, "pi_1");
    assert.equal(s.method, "stripe");
    assert.equal(s.status, "refunded");
    assert.equal(s.sort, "amount");
    assert.equal(s.desc, false);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?order=1111&ref=pi_1&method=stripe&status=refunded&sort=amount&size=50&page=3");
    assert.equal(grid.queryURL(s), "/admin/payments?offset=100&limit=50&order=1111&provider_ref=pi_1&method=stripe&status=refunded&sort=amount");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-amount"))), "?sort=-amount");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=created_at"))), "?sort=created_at");
    const bad = grid.stateFromQuery(q("status=paid&sort=total&size=7&page=1.5"));
    assert.deepEqual(bad, grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--amount")).sort, "created_at");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("order=%20&ref=%20&method=%20"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("ref=%20ab%20"))), "?ref=ab");
});

test("gridHTML: short ids, order link, method, status, amount, provider ref, date", () => {
    const s = grid.createState();
    s.status = "completed";
    const html = grid.gridHTML(s, payments(), 45, view);
    assert.match(html, /<td title="aaaabbbb-1111-2222-3333-444455556666"><code class="admin-ref">#aaaabbbb<\/code><\/td>/);
    assert.match(html, /<td title="11112222-0000-0000-0000-000000000000"><a href="\/admin\/orders\/11112222-0000-0000-0000-000000000000" data-link><code class="admin-ref">#11112222<\/code><\/a><\/td>/);
    assert.match(html, /<td>acme&lt;x&gt;<\/td>/);
    assert.match(html, /<td><span class="badge badge-success">completed<\/span><\/td>/);
    assert.match(html, /<td class="num">25\.00 EUR<\/td>/);
    assert.match(html, /<td class="num">0\.00 EUR<\/td>/, "a missing amount is zero");
    assert.match(html, /<td><code>pi_&lt;1&gt;<\/code><\/td>/);
    assert.equal((html.match(/<td><span class="admin-muted">—<\/span><\/td>/g) || []).length, 2, "no provider ref");
    assert.match(html, /<td>D:2026-03-01<\/td>/);
    assert.match(html, /<a href="\/admin\/orders\/33334444-0000" data-link>View order<\/a>/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-tx-sort="created_at">Date<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /class="num" aria-sort="none"><button type="button" class="admin-sort-button" data-tx-sort="amount">Amount</);
    assert.match(html, /<option value="completed" selected>completed<\/option>/);
    assert.match(html, /data-tx-filter="ref" value=""/);
    assert.match(html, /data-tx-filter="method" value=""/);
    assert.match(html, /Transactions 1–20 of 45/);
    assert.match(html, /aria-label="Transaction pages"/);
    s.offset = 20;
    assert.match(grid.gridHTML(s, payments(), 45, view), /Transactions 21–40 of 45/);
    assert.match(grid.gridHTML(s, [], 0, view), /colspan="8" class="admin-muted">No transactions found\./);
    assert.match(grid.gridHTML(s, [], 0, { loading: true }), /colspan="8">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { error: "x<y" }), /colspan="8" role="alert">x&lt;y</);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: payments(), 20: [{ id: "77778888-0000", order_id: "o9", method: "manual", status: "pending", amount: 100, currency: "EUR", created_at: "2025-01-01" }] },
        api: async (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { payments: fake.pages[offset] || [], total: 21 } };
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
    const status = host.querySelector('[data-tx-select="status"]');
    status.value = "refunded";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0], "/admin/payments?offset=0&limit=20&status=refunded&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const ref = host.querySelector('[data-tx-filter="ref"]');
    ref.value = "pi_";
    ref.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2], "/admin/payments?offset=0&limit=20&provider_ref=pi_&status=refunded&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-tx-filter="ref"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-tx-filter="method"]'));
    const method = host.querySelector('[data-tx-filter="method"]');
    method.value = "stripe";
    method.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.match(fake.calls[3], /&provider_ref=pi_&method=stripe&/);
    await waitFor(() => host.querySelector('[data-tx-sort="amount"]'));
    host.querySelector('[data-tx-sort="amount"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4], /sort=amount$/);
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
    const input = host.querySelector('[data-tx-filter="order"]');
    input.value = "1";
    input.dispatchEvent({ type: "input" });
    input.value = "11";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1], /&order=11&/);
});

test("mount: reads the view from the query and reports it after each load; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("ref=pi&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0], /^\/admin\/payments\?offset=160&limit=20&provider_ref=pi&/);
    assert.match(fake.calls[1], /^\/admin\/payments\?offset=20&limit=20&provider_ref=pi&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?ref=pi&page=2"]);
    await waitFor(() => host.querySelector('[data-tx-filter="method"]'));
    const method = host.querySelector('[data-tx-filter="method"]');
    method.value = "acme";
    method.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?ref=pi&method=acme");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), formatMoney: view.formatMoney, formatDate: view.formatDate });
    assert.match(host.innerHTML, /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { payments: payments(), total: 3 } });
    assert.ok(await waitFor(() => /#aaaabbbb/.test(host.innerHTML)));
    pending[0].resolve({ data: { payments: [], total: 0 } });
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
    assert.ok(await waitFor(() => /role="alert">Failed to load transactions\.</.test(host.innerHTML)));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load transactions\.</.test(host.innerHTML) && pending.length === 6));
});

test("admin.js mounts the transactions grid; the old client-side list is gone", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderTransactionsGrid("), src.indexOf("function renderPromotionsGrid("));
    assert.match(render, /ShopandaTransactionsGrid\.mount\(\{/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatMoney: formatMoney,\s+formatDate: formatDate/);
    assert.doesNotMatch(src, /payments-status-filter|admin\/payments\?offset=0&limit=50/);
});
