"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/idempotency_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => (d ? "D:" + d : "") };

function records() {
    return [
        { plugin_slug: "erp", idempotency_key: "order/1 <x>", method: "POST", path: "/api/v1/integrations/erp/orders", status_code: 201, completed: true, created_at: "c1" },
        { plugin_slug: "crm", idempotency_key: "k2", method: "PUT", path: "/p", status_code: 0, completed: false, created_at: "c2" }
    ];
}

test("queryURL: newest first by default; key from two characters; oldest first", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/integrations/idempotency?offset=0&limit=20&sort=-created_at");
    s.key = " ab&c ";
    s.offset = 40;
    s.desc = false;
    assert.equal(grid.queryURL(s), "/admin/integrations/idempotency?offset=40&limit=20&key=ab%26c&sort=created_at");
    s.key = " a ";
    assert.doesNotMatch(grid.queryURL(s), /key=/, "the key filter starts at two characters");
});

test("stateQuery and stateFromQuery round-trip key, sort, size and page", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("key=ab%26c&sort=created_at&size=50&page=3"));
    assert.deepEqual([s.key, s.desc, s.limit, s.offset], ["ab&c", false, 50, 100]);
    assert.equal(grid.stateQuery(s), "?key=ab%26c&sort=created_at&size=50&page=3");
    s.key = "  ";
    assert.equal(grid.stateQuery(s), "?sort=created_at&size=50&page=3");
    s.key = " x ";
    assert.match(grid.stateQuery(s), /^\?key=x&/);
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-created_at"))), "");
    assert.deepEqual(grid.stateFromQuery(q("sort=key&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("page=2")).offset, 20);
});

test("detailHref encodes plugin and key", () => {
    assert.equal(grid.detailHref({ plugin_slug: "e r", idempotency_key: "a/b?c" }), "/admin/integrations/idempotency/e%20r/a%2Fb%3Fc");
    assert.equal(grid.detailHref({}), "/admin/integrations/idempotency//");
});

test("gridHTML: columns, the record link, the sort head, the pager without a total, states", () => {
    const s = grid.createState();
    const html = grid.gridHTML(s, records(), Object.assign({ hasNext: true }, view));
    assert.match(html, /<tr><td>erp<\/td><td><a href="\/admin\/integrations\/idempotency\/erp\/order%2F1%20%3Cx%3E" data-link>order\/1 &lt;x&gt;<\/a><\/td><td>POST<\/td><td>\/api\/v1\/integrations\/erp\/orders<\/td><td>201<\/td><td><span class="badge badge-[a-z]+">yes<\/span><\/td><td>D:c1<\/td><\/tr>/);
    assert.match(html, /<tr><td>crm<\/td><td><a href="[^"]+" data-link>k2<\/a><\/td><td>PUT<\/td><td>\/p<\/td><td><\/td><td><span class="badge badge-[a-z]+">no<\/span><\/td><td>D:c2<\/td><\/tr>/);
    assert.notEqual(html.match(/badge badge-([a-z]+)">yes/)[1], html.match(/badge badge-([a-z]+)">no/)[1], "done and not done look different");
    assert.match(html, /<th scope="col">Plugin<\/th><th scope="col">Key<\/th><th scope="col">Method<\/th><th scope="col">Path<\/th><th scope="col">Status<\/th><th scope="col">Completed<\/th><th scope="col" aria-sort="descending"><button type="button" class="admin-sort-button" data-idem-sort>Created<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th>/);
    assert.match(html, /aria-label="Idempotency record pages"/);
    assert.match(html, /Records from 1/);
    assert.doesNotMatch(html, /Last/, "no total, no Last");
    assert.match(html, /data-pager-page="2">Next/, "has_more enables Next");
    assert.match(grid.gridHTML(s, records(), view), /data-pager-page="2" disabled>Next/);
    assert.match(grid.gridHTML(s, [{ completed: "yes", plugin_slug: "<p>", path: "<q>", method: "<m>" }], view), /<td>&lt;p&gt;<\/td>.*<td>&lt;m&gt;<\/td><td>&lt;q&gt;<\/td><td><\/td><td><span class="badge badge-[a-z]+">no</);
    s.desc = false;
    s.offset = 20;
    s.key = 'x"y&z';
    const other = grid.gridHTML(s, [], view);
    assert.match(other, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-idem-sort>Created<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(other, /data-idem-filter value="x&quot;y&amp;z"/);
    assert.match(other, /colspan="7" class="admin-muted">No records on this page\./);
    assert.match(other, /Records from 21/);
    s.offset = 0;
    assert.match(grid.gridHTML(s, [], view), /colspan="7" class="admin-muted">No idempotency records found\./);
    assert.match(grid.gridHTML(s, [], { loading: true }), /colspan="7">Loading…/);
    assert.match(grid.gridHTML(s, [], { error: "x<y" }), /colspan="7" role="alert">x&lt;y</);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: records(), 20: [{ plugin_slug: "erp", idempotency_key: "k3", created_at: "c3" }] },
        api: async (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { records: fake.pages[offset] || [], has_more: offset === 0 } };
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount(Object.assign({ host, api: fake.api, formatDate: view.formatDate, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, ui };
}

test("mount: next page, filter, sort and size reload; focus returns to the filter", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.match(host.innerHTML, /Loading…/);
    assert.ok(await waitFor(() => /k2/.test(host.innerHTML)));
    assert.match(host.innerHTML, /data-pager-page="2">Next/);
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /k3/.test(host.innerHTML)));
    assert.equal(fake.calls[1], "/admin/integrations/idempotency?offset=20&limit=20&sort=-created_at");
    assert.match(host.innerHTML, /data-pager-page="3" disabled>Next/, "no more: Next is off");
    const key = host.querySelector("[data-idem-filter]");
    key.value = "or";
    key.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2], "/admin/integrations/idempotency?offset=0&limit=20&key=or&sort=-created_at");
    assert.equal(ui.state.key, "or");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector("[data-idem-filter]")), "focus returns to the filter");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    host.querySelector("[data-idem-sort]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.equal(fake.calls[4], "/admin/integrations/idempotency?offset=0&limit=20&key=or&sort=created_at");
    assert.ok(await waitFor(() => /Created<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/.test(host.innerHTML)));
    host.querySelector("[data-idem-sort]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.match(fake.calls[5], /sort=-created_at$/, "a second click reverses");
    await waitFor(() => /k2/.test(host.innerHTML));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 7));
    await waitFor(() => /k3/.test(host.innerHTML));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 8));
    assert.match(fake.calls[7], /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-idem-filter]")));
    const input = host.querySelector("[data-idem-filter]");
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "ab";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    assert.equal(fake.calls.length, 1, "nothing is asked before the wait ends");
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1], /&key=ab&/);
});

test("mount: reads the view from the query and reports it; reload keeps it", async () => {
    const fake = fakeAPI();
    const states = [];
    const { ui, host } = mountGrid(fake, { query: new URLSearchParams("key=k3&sort=created_at&page=2"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => states.length === 1));
    assert.equal(fake.calls[0], "/admin/integrations/idempotency?offset=20&limit=20&key=k3&sort=created_at");
    assert.deepEqual(states, ["?key=k3&sort=created_at&page=2"]);
    assert.match(host.querySelector("[data-idem-filter]").getAttribute("value"), /k3/);
    ui.reload();
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 2));
    assert.equal(fake.calls[1], fake.calls[0], "reload keeps the view");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const states = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, formatDate: view.formatDate, onState: (qs) => states.push(qs), api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })) });
    ui.reload();
    pending[1].resolve({ data: { records: records(), has_more: true } });
    assert.ok(await waitFor(() => /k2/.test(host.innerHTML)));
    pending[0].reject(new Error("late"));
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /k2/, "a late failure does not replace the page");
    ui.reload();
    ui.reload();
    pending[3].resolve({ data: { records: records() } });
    assert.ok(await waitFor(() => /k2/.test(host.innerHTML) && pending.length === 4));
    pending[2].resolve({ data: { records: [], has_more: true } });
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /k2/, "the older answer does not replace the page");
    assert.equal(states.length, 2, "a dropped answer does not report the view");
    ui.reload();
    pending[4].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have settings access\./.test(host.innerHTML)));
    ui.reload();
    pending[5].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(host.innerHTML)));
    ui.reload();
    pending[6].resolve({ data: { records: records(), has_more: true } });
    assert.ok(await waitFor(() => /data-pager-page="2">Next/.test(host.innerHTML)));
    ui.reload();
    pending[7].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load idempotency records\.</.test(host.innerHTML)));
    assert.match(host.innerHTML, /data-pager-page="2" disabled>Next/, "an error turns Next off");
    ui.reload();
    pending[8].resolve({ data: { records: records(), has_more: true } });
    assert.ok(await waitFor(() => /data-pager-page="2">Next/.test(host.innerHTML)));
    ui.reload();
    pending[9].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load idempotency records\.</.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /k2|data-pager-page="2">Next/, "a bad answer clears the page and Next");
    ui.reload();
    pending[10].resolve({ data: { records: records(), has_more: "yes" } });
    assert.ok(await waitFor(() => /k2/.test(host.innerHTML)));
    assert.match(host.innerHTML, /data-pager-page="2" disabled>Next/, "only true means more");
    ui.reload();
    pending[11].resolve({ error: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load idempotency records\.</.test(host.innerHTML)));
    ui.reload();
    pending[12].resolve(null);
    assert.ok(await waitFor(() => pending.length === 13 && /Failed to load idempotency records\./.test(host.innerHTML)));
});

test("admin.js mounts the grid; the view stays in this screen's address only", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const page = src.slice(src.indexOf("function renderIntegrationIdempotencyGrid("), src.indexOf("function renderIntegrationIdempotencyDetail("));
    assert.match(page, /var grid = document\.getElementById\("idempotency-grid"\);\s+var screenPath = location\.pathname;\s+ShopandaIdempotencyGrid\.mount\(\{\s+host: grid,\s+api: api,/);
    assert.match(page, /query: new URLSearchParams\(location\.search\)/);
    assert.match(page, /if \(location\.pathname !== screenPath\) \{\s+return;\s+\}\s+routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(page, /formatDate: formatJobTimestamp/);
    assert.doesNotMatch(page, /offset=0&limit=50|No idempotency records yet/);
});
