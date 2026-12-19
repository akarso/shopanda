"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/vouchers_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d };

function vouchers() {
    return [
        { id: "v1", code: "ABCD-EFGH-<JK>", status: "partially_redeemed", redeemed_count: 2, max_redemptions: 5, email: "ala<x>@example.test", order_id: "aaaabbbb-cccc-4ddd-8eee-ffff00001111", issued_at: "2026-03-01" },
        { id: "v2", code: "WXYZ-0000-1111", status: "void", redeemed_count: 1, max_redemptions: 3, email: "", order_id: "o2", issued_at: "2026-02-01" },
        { id: "v3", code: "QQQQ-RRRR-SSSS", status: "redeemed", redeemed_count: 1, max_redemptions: 1, email: "b@example.test", order_id: "o3", issued_at: "2026-01-01" },
        { id: "v4", code: "TTTT-VVVV-WWWW", status: "issued", max_redemptions: 2, email: "c@example.test", order_id: "o4", issued_at: "2026-01-02" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/vouchers?offset=0&limit=20&sort=-issued_at");
    s.code = " ab&cd ";
    s.email = " a&b ";
    s.status = "void";
    s.offset = 40;
    grid.sortBy(s, "balance");
    assert.equal(grid.queryURL(s), "/admin/vouchers?offset=0&limit=20&code=ab%26cd&email=a%26b&status=void&sort=balance");
    grid.sortBy(s, "balance");
    assert.match(grid.queryURL(s), /sort=-balance$/);
    grid.sortBy(s, "issued_at");
    assert.match(grid.queryURL(s), /sort=issued_at$/, "a new column sorts ascending");
    grid.sortBy(s, "balance");
    assert.match(grid.queryURL(s), /sort=balance$/, "from an ascending column too");
    s.code = "a";
    s.email = "b";
    assert.doesNotMatch(grid.queryURL(s), /code=|email=/, "the text filters start at two characters");
});

test("stateQuery and stateFromQuery: status, sort and page round-trip; code and email never go in", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("code=ABCD&email=a%40b&status=redeemed&sort=-balance&size=50&page=3"));
    assert.equal(s.code, "", "a code in the address is ignored");
    assert.equal(s.email, "", "an email in the address is ignored");
    assert.equal(s.status, "redeemed");
    assert.equal(s.sort, "balance");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?status=redeemed&sort=-balance&size=50&page=3");
    s.code = "ABCD-EFGH";
    s.email = "ala@example.test";
    assert.equal(grid.stateQuery(s), "?status=redeemed&sort=-balance&size=50&page=3");
    const oldest = grid.stateFromQuery(q("sort=issued_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=issued_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-issued_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=balance"))), "?sort=balance");
    assert.deepEqual(grid.stateFromQuery(q("status=used&sort=code&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--balance")).sort, "issued_at");
    assert.equal(grid.stateFromQuery(q("status=partially_redeemed")).status, "partially_redeemed");
});

test("gridHTML: code, status, used, left (void is 0), buyer, order link, issued, actions; read-only", () => {
    const s = grid.createState();
    s.status = "void";
    const html = grid.gridHTML(s, vouchers(), 45, Object.assign({ canWrite: true }, view));
    assert.match(html, /<tr data-voucher-id="v1"><td><code>ABCD-EFGH-&lt;JK&gt;<\/code><\/td><td><span class="badge badge-[a-z]+">partially_redeemed<\/span><\/td><td>2 \/ 5<\/td><td>3<\/td><td>ala&lt;x&gt;@example\.test<\/td>/);
    assert.match(html, /<td title="aaaabbbb-cccc-4ddd-8eee-ffff00001111"><a href="\/admin\/orders\/aaaabbbb-cccc-4ddd-8eee-ffff00001111" data-link><code class="admin-ref">#aaaabbbb<\/code><\/a><\/td><td>D:2026-03-01<\/td>/);
    assert.match(html, /<td>1 \/ 3<\/td><td>0<\/td><td><span class="admin-muted">—<\/span><\/td>/, "void: none left; no email: a dash");
    assert.match(html, /<td>0 \/ 2<\/td><td>2<\/td>/, "no redemptions yet");
    assert.match(html, /data-download-voucher-pdf="v1">PDF<\/button> <button type="button" data-redeem-voucher="v1">Redeem<\/button> <button type="button" data-unredeem-voucher="v1">Unredeem<\/button> <button type="button" data-resend-order-vouchers-email="aaaabbbb-cccc-4ddd-8eee-ffff00001111">Resend email<\/button>/);
    assert.doesNotMatch(html, /data-redeem-voucher="v2"|data-unredeem-voucher="v2"/, "a void voucher cannot be redeemed or unredeemed");
    assert.doesNotMatch(html, /data-redeem-voucher="v3"/, "a used-up voucher cannot be redeemed");
    assert.match(html, /data-unredeem-voucher="v3"/);
    assert.match(html, /data-redeem-voucher="v4"/);
    assert.doesNotMatch(html, /data-unredeem-voucher="v4"/, "nothing to unredeem");
    assert.match(html, /<th scope="col">Used<\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-voucher-sort="balance">Left<\/button><\/th>/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-voucher-sort="issued_at">Issued<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /<option value="void" selected>Void<\/option>/);
    assert.match(html, /<option value="" >|<option value="">All<\/option>/);
    assert.match(html, /Vouchers 1–20 of 45/);
    assert.match(html, /aria-label="Voucher pages"/);
    s.sort = "balance";
    s.desc = false;
    s.code = 'a"b';
    assert.match(grid.gridHTML(s, [], 0, view), /aria-sort="ascending"><button type="button" class="admin-sort-button" data-voucher-sort="balance">Left<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(grid.gridHTML(s, [], 0, view), /data-voucher-filter="code" value="a&quot;b"/);
    const odd = grid.gridHTML(s, [{ id: 'v"5', code: "X", status: "partially_redeemed", redeemed_count: 1, max_redemptions: 2, order_id: 'o"<5' }], 1, Object.assign({ canWrite: true }, view));
    assert.match(odd, /data-download-voucher-pdf="v&quot;5"/);
    assert.match(odd, /data-redeem-voucher="v&quot;5"/);
    assert.match(odd, /data-resend-order-vouchers-email="o&quot;&lt;5"/);
    assert.match(odd, /<a href="\/admin\/orders\/o%22%3C5" data-link><code class="admin-ref">#o&quot;&lt;5<\/code>/);
    const ro = grid.gridHTML(s, vouchers(), 4, Object.assign({ canWrite: false }, view));
    assert.match(ro, /data-download-voucher-pdf="v1">PDF<\/button><\/td>/, "read-only keeps the PDF");
    assert.doesNotMatch(ro, /data-redeem-voucher|data-unredeem-voucher|data-resend-order-vouchers-email/);
    assert.match(grid.gridHTML(s, [], 0, view), /colspan="8" class="admin-muted">No vouchers found\./);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ loading: true }, view)), /colspan="8">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ error: "x<y" }, view)), /colspan="8" role="alert">x&lt;y</);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: vouchers(), 20: [{ id: "v9", code: "LATE-LATE-LATE", status: "issued", max_redemptions: 1, order_id: "o9", issued_at: "2025-01-01" }] },
        api: async (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { vouchers: fake.pages[offset] || [], total: 21 } };
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount(Object.assign({ host, api: fake.api, canWrite: true, formatDate: view.formatDate, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, ui };
}

test("mount: the register actions are bound after each paint with a reload", async () => {
    const fake = fakeAPI();
    const bound = [];
    const { host } = mountGrid(fake, { bindActions: (el, reload) => bound.push({ el, reload, row: !!el.querySelector('[data-redeem-voucher="v1"]') }) });
    assert.ok(await waitFor(() => bound.some((b) => b.row)));
    assert.equal(bound[0].el, host);
    assert.equal(bound[0].row, false, "the loading paint has no rows yet");
    const before = fake.calls.length;
    await bound[bound.length - 1].reload();
    assert.equal(fake.calls.length, before + 1, "reload fetches the page again");
});

test("mount: filters, status, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-voucher-id="v9"]')));
    assert.match(host.innerHTML, /Vouchers 21–21 of 21/);
    fake.calls.length = 0;
    const status = host.querySelector("[data-voucher-select]");
    status.value = "issued";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0], "/admin/vouchers?offset=0&limit=20&status=issued&sort=-issued_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const code = host.querySelector('[data-voucher-filter="code"]');
    code.value = "abcd";
    code.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2], "/admin/vouchers?offset=0&limit=20&code=abcd&status=issued&sort=-issued_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-voucher-filter="code"]')), "focus returns to the code filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    const email = host.querySelector('[data-voucher-filter="email"]');
    email.value = "ala";
    email.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.equal(fake.calls[4], "/admin/vouchers?offset=0&limit=20&code=abcd&email=ala&status=issued&sort=-issued_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-voucher-filter="email"]')), "focus returns to the email filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    await waitFor(() => host.querySelector('[data-voucher-sort="balance"]'));
    host.querySelector('[data-voucher-sort="balance"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 7));
    assert.match(fake.calls[6], /offset=0&.*sort=balance$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 8));
    assert.match(fake.calls[7], /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: read-only shows only the PDF action", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake, { canWrite: false });
    assert.ok(await waitFor(() => host.querySelector('[data-download-voucher-pdf="v1"]')));
    assert.equal(host.querySelector("[data-redeem-voucher]"), null);
    assert.equal(host.querySelector("[data-resend-order-vouchers-email]"), null);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector('[data-voucher-filter="email"]');
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "al";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1], /&email=al&/);
});

test("mount: reads the view from the query and reports it after each load, without the filters; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("status=void&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0], /^\/admin\/vouchers\?offset=160&limit=20&status=void&/);
    assert.match(fake.calls[1], /^\/admin\/vouchers\?offset=20&limit=20&status=void&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?status=void&page=2"]);
    await waitFor(() => host.querySelector('[data-voucher-filter="email"]'));
    const email = host.querySelector('[data-voucher-filter="email"]');
    email.value = "ala@example.test";
    email.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?status=void", "the email stays out of the address");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), canWrite: true, formatDate: view.formatDate });
    const box = () => host.innerHTML;
    assert.match(box(), /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { vouchers: vouchers(), total: 4 } });
    assert.ok(await waitFor(() => host.querySelector('[data-voucher-id="v1"]')));
    pending[0].resolve({ data: { vouchers: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-voucher-id="v1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have voucher access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load vouchers\.</.test(box())));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load vouchers\.</.test(box()) && pending.length === 6));
});

test("admin.js mounts the vouchers grid and reads the order panel from data", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderVouchersGrid("), src.indexOf("function refreshVouchersNavVisibility("));
    assert.match(render, /ShopandaVouchersGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("vouchers\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatDate: formatDate,\s+bindActions: bindVoucherActions/);
    assert.doesNotMatch(src, /admin\/vouchers\?limit=50|voucher-lookup-form/);
    const panel = src.slice(src.indexOf("function mountOrderVouchersPanel("), src.indexOf("function renderVouchersGrid("));
    assert.match(panel, /var rows = \(res && res\.data && res\.data\.vouchers\) \|\| \[\];/);
    assert.doesNotMatch(src, /res\.vouchers/);
});
