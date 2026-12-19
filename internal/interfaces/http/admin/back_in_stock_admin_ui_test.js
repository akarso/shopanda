"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_pager.js");
const bis = require("./dist/back_in_stock_admin_ui.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

function signups() {
    return [
        { id: "s1", email: "ala@example.test", customer_id: "c 1", customer_name: "Ala Nowak", product_id: "p1", product_name: "Boot", product_slug: "boot", status: "confirmed", created_at: "2026-12-01T10:00:00Z", confirmed_at: "2026-12-02T10:00:00Z" },
        { id: "s2", email: "bob@<x>.test", customer_id: "", product_id: "p2", product_name: "", product_slug: "", status: "pending", created_at: "2026-11-01T10:00:00Z" },
        { id: "s3", email: "cy@example.test", customer_id: "c3", customer_name: "", product_id: "p1", product_name: "Boot", status: "notified", created_at: "2026-10-01T10:00:00Z", notified_at: "2026-10-05T10:00:00Z" }
    ];
}

test("listURL and exportURL: newest first by default; filters start at two characters", () => {
    const s = bis.createState();
    assert.equal(bis.listURL(s), "/admin/back-in-stock?offset=0&limit=20");
    assert.equal(bis.exportURL(s), "/admin/back-in-stock/export");
    s.email = " a ";
    s.customer = " no ";
    s.product = "a&b";
    s.status = "pending";
    s.oldest = true;
    s.offset = 40;
    assert.equal(bis.listURL(s), "/admin/back-in-stock?offset=40&limit=20&customer=no&product=a%26b&status=pending&sort=created_at");
    assert.equal(bis.exportURL(s), "/admin/back-in-stock/export?customer=no&product=a%26b&status=pending&sort=created_at");
    s.email = "ala@";
    assert.match(bis.listURL(s), /&email=ala%40&/);
});

test("stateQuery and stateFromQuery: round trip; email and customer never in the address", () => {
    const q = (x) => new URLSearchParams(x);
    assert.equal(bis.stateQuery(bis.createState()), "");
    const s = bis.stateFromQuery(q("product=Boot%201&status=notified&sort=created_at&size=50&page=3&email=ala%40x&customer=Ala"));
    assert.equal(s.product, "Boot 1");
    assert.equal(s.status, "notified");
    assert.equal(s.oldest, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(s.email, "", "an email in a pasted link is ignored");
    assert.equal(s.customer, "");
    s.email = "ala@x";
    s.customer = "Ala";
    assert.equal(bis.stateQuery(s), "?product=Boot%201&status=notified&sort=created_at&size=50&page=3");
    assert.deepEqual(bis.stateFromQuery(q("status=gone&sort=-created_at&size=7&page=2.5")), bis.createState());
    assert.equal(bis.stateFromQuery(q("page=0")).offset, 0);
});

test("gridHTML: rows, account link, product, status step; actions by permission", () => {
    const s = bis.createState();
    s.selected = ["s1"];
    const fmt = (v) => "D:" + String(v).slice(0, 10);
    const html = bis.gridHTML(s, signups(), 45, { canWrite: true, formatDate: fmt });
    assert.match(html, /data-bis-row="s1" aria-label="Select sign-up ala@example\.test" checked>/);
    assert.match(html, /data-bis-row="s3" aria-label="Select sign-up cy@example\.test">/);
    assert.match(html, /<a href="\/admin\/customers\/c%201" data-link>Ala Nowak<\/a>/);
    assert.match(html, /<a href="\/admin\/customers\/c3" data-link>account<\/a>/, "no name: account");
    assert.match(html, /<td>bob@&lt;x&gt;\.test<\/td>/, "a guest has no account link");
    assert.match(html, /data-link>Boot<\/a> <code>boot<\/code>/);
    assert.match(html, /data-link>p2<\/a><\/td>/, "no name: the product id");
    assert.match(html, /<td>confirmed D:2026-12-02<\/td>/);
    assert.match(html, /<td>pending<\/td>/);
    assert.match(html, /<td>D:2026-12-01<\/td>/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-bis-sort>Signed up<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /data-bis-page-toggle aria-label="Select all sign-ups on this page" data-indeterminate="1">/);
    assert.match(html, /Sign-ups 1–20 of 45/);
    assert.match(html, /1 selected/);
    assert.match(html, /<button type="button" data-bis-export-selected>Export selected/);
    assert.match(html, /class="admin-button-danger" data-bis-unsubscribe>Unsubscribe selected/);
    assert.match(html, /<option value="" selected>All statuses<\/option>/);
    const ro = bis.gridHTML(bis.createState(), signups(), 3, { canWrite: false });
    assert.doesNotMatch(ro, /data-bis-unsubscribe/);
    assert.match(ro, /data-bis-export-selected disabled>/);
    assert.match(ro, /data-bis-page-toggle aria-label="Select all sign-ups on this page">/);
    s.oldest = true;
    s.selected = ["s1", "s2", "s3"];
    assert.match(bis.gridHTML(s, signups(), 3, { canWrite: true }), /data-bis-page-toggle aria-label="Select all sign-ups on this page" checked>/);
    assert.match(bis.gridHTML(s, [], 0, { canWrite: true }), /data-bis-page-toggle aria-label="Select all sign-ups on this page" disabled>/);
    assert.match(bis.gridHTML(s, [], 0, { canWrite: true }), /aria-sort="ascending">.*Signed up<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(bis.gridHTML(s, [], 0, { canWrite: true }), /colspan="5" class="empty-state">No sign-ups match\./);
});

test("refusalText names sign-ups by email", () => {
    const text = bis.refusalText({ error: { message: "2 sign-ups could not be unsubscribed; nothing was changed", details: { rows: [{ signup_id: "s3", message: "sign-up is notified; only pending or confirmed sign-ups can be unsubscribed" }, { signup_id: "zz", message: "sign-up not found" }] } } }, { s3: "cy@example.test" });
    assert.equal(text, "2 sign-ups could not be unsubscribed; nothing was changed cy@example.test: sign-up is notified; only pending or confirmed sign-ups can be unsubscribed; zz: sign-up not found.");
    assert.equal(bis.refusalText(null, {}), "Sign-ups could not be unsubscribed. Nothing was changed.");
});

function fakeAPI() {
    const calls = [];
    const downloads = [];
    const fake = {
        calls,
        downloads,
        postResponse: { data: { unsubscribed: 2 } },
        downloadError: null,
        pages: { 0: signups(), 20: [{ id: "s9", email: "z@example.test", product_id: "p9", status: "pending", created_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { signups: fake.pages[offset] || [], total: 21 } };
        },
        download: (path, options) => {
            downloads.push({ path, method: options && options.method, body: options && options.body ? JSON.parse(options.body) : null });
            return fake.downloadError ? Promise.reject(fake.downloadError) : Promise.resolve();
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = bis.mount(Object.assign({ host, api: fake.api, download: fake.download, canWrite: true, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra || {}));
    return { host, ui };
}

function tick(host, id) {
    const box = host.querySelector('[data-bis-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-bis-msg]").innerHTML;
}

test("mount: ticks across pages; unsubscribe asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(answer); } });
    assert.ok(await waitFor(() => host.querySelector('[data-bis-row="s1"]')));
    tick(host, "s1");
    assert.equal(host.querySelector("[data-bis-page-toggle]").indeterminate, true);
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-bis-row="s9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    assert.equal(fake.calls.length, 2);
    tick(host, "s9");
    assert.deepEqual(ui.state.selected, ["s1", "s9"]);
    assert.match(host.querySelector("[data-bis-count]").innerHTML, /2 selected/);

    host.querySelector("[data-bis-unsubscribe]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Unsubscribe 2 sign-ups? They will not get the back-in-stock email.");
    assert.equal(asked[0][1].danger, true);
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector("[data-bis-unsubscribe]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Unsubscribed 2 sign-ups\./.test(msg(host))));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/back-in-stock/unsubscribe");
    assert.deepEqual(post.body, { signup_ids: ["s1", "s9"] });
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: a refusal keeps the selection and names the sign-up; unsubscribe without confirm", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-bis-row="s3"]')));
    tick(host, "s3");
    fake.postResponse = { error: { message: "1 sign-up could not be unsubscribed; nothing was changed", details: { rows: [{ signup_id: "s3", message: "sign-up is notified" }] } } };
    host.querySelector("[data-bis-unsubscribe]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /cy@example\.test: sign-up is notified/.test(msg(host))));
    assert.deepEqual(ui.state.selected, ["s3"]);

    const head = host.querySelector("[data-bis-page-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["s3", "s1", "s2"]);
    host.querySelector("[data-bis-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
});

test("mount: export all uses the filters; export selected POSTs the ticks; errors show", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-bis-row="s1"]')));
    const status = host.querySelector("[data-bis-status]");
    status.value = "pending";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    await waitFor(() => host.querySelector("[data-bis-export]"));
    host.querySelector("[data-bis-export]").dispatchEvent({ type: "click" });
    assert.deepEqual(fake.downloads[0], { path: "/admin/back-in-stock/export?status=pending", method: undefined, body: null });
    tick(host, "s2");
    host.querySelector("[data-bis-export-selected]").dispatchEvent({ type: "click" });
    assert.deepEqual(fake.downloads[1], { path: "/admin/back-in-stock/export", method: "POST", body: { signup_ids: ["s2"] } });
    fake.downloadError = new Error("Export failed badly.");
    host.querySelector("[data-bis-export-selected]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Export failed badly\./.test(msg(host))));
    fake.downloadError = new Error("");
    host.querySelector("[data-bis-export]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Export failed\./.test(msg(host))));
});

test("mount: filters, status, sort and page size reload from the first page; focus kept; debounce restarts", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host, ui } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-bis-row="s9"]')));
    fake.calls.length = 0;
    const email = host.querySelector('[data-bis-filter="email"]');
    email.value = "a";
    email.dispatchEvent({ type: "input" });
    email.value = "al";
    email.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    assert.equal(ui.state.offset, 0);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/back-in-stock?offset=0&limit=20&email=al");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-bis-filter="email"]')), "focus returns to the filter");

    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    await waitFor(() => host.querySelector('[data-bis-row="s9"]'));
    host.querySelector("[data-bis-status]").value = "notified";
    host.querySelector("[data-bis-status]").dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2].url, "/admin/back-in-stock?offset=0&limit=20&email=al&status=notified");

    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    await waitFor(() => host.querySelector('[data-bis-row="s9"]'));
    host.querySelector("[data-bis-sort]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4].url, /^\/admin\/back-in-stock\?offset=0&.*&sort=created_at$/);
    await waitFor(() => host.querySelector("[data-bis-sort]"));
    host.querySelector("[data-bis-sort]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.doesNotMatch(fake.calls[5].url, /sort=/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    host.querySelector("[data-pager-size]").value = "50";
    host.querySelector("[data-pager-size]").dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 7));
    assert.match(fake.calls[6].url, /offset=0&limit=50/);
});

test("mount: reads the view from the query and reports it; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { canWrite: false, query: new URLSearchParams("product=boot&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/back-in-stock\?offset=160&limit=20&product=boot$/);
    assert.match(fake.calls[1].url, /^\/admin\/back-in-stock\?offset=20&limit=20&product=boot$/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?product=boot&page=2"]);
    assert.equal(host.querySelector("[data-bis-unsubscribe]"), null);
});

test("mount: errors; a late answer to an older request is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = bis.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), download: () => Promise.resolve(), canWrite: true });
    ui.reload();
    pending[1].resolve({ data: { signups: signups(), total: 3 } });
    assert.ok(await waitFor(() => host.querySelector('[data-bis-row="s1"]')));
    pending[0].resolve({ data: { signups: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-bis-row="s1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have customer access\./.test(host.querySelector("[data-bis-grid]").innerHTML)));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(host.querySelector("[data-bis-grid]").innerHTML)));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load sign-ups\.</.test(host.querySelector("[data-bis-grid]").innerHTML)));
});

test("admin.js mounts the grid and downloads by GET or POST", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderBackInStockPage("), src.indexOf("function renderCustomersGrid("));
    assert.match(render, /ShopandaBackInStockAdminUI\.mount\(\{/);
    assert.match(render, /download: downloadBackInStockExport/);
    assert.match(render, /canWrite: userHasPermission\("customers\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /confirm: confirmAdmin/);
    assert.match(render, /init\.method = options\.method;\s+init\.body = options\.body;/);
    assert.doesNotMatch(src, /BACK_IN_STOCK_PAGE_SIZE/);
});
