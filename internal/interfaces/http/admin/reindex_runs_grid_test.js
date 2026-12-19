"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/reindex_runs_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => (d ? "D:" + d : "") };

function runs() {
    return [
        { id: "run-1", scope: "products", scope_params: { requested_scope: "categories" }, status: "failed", processed_count: 3, total_count: 5, started_at: "s1", finished_at: "f1", last_error: "boom <x>" },
        { id: "run-2", scope: "all", scope_params: {}, status: "processing", started_at: "s2" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/search/reindex?offset=0&limit=20&sort=-started_at");
    s.id = " ab&c ";
    s.scope = "products";
    s.status = "failed";
    s.offset = 40;
    grid.sortBy(s, "status");
    assert.equal(grid.queryURL(s), "/admin/search/reindex?offset=0&limit=20&id=ab%26c&scope=products&status=failed&sort=status");
    grid.sortBy(s, "status");
    assert.match(grid.queryURL(s), /sort=-status$/);
    grid.sortBy(s, "finished_at");
    assert.match(grid.queryURL(s), /sort=finished_at$/, "a new column sorts ascending");
    grid.sortBy(s, "started_at");
    assert.match(grid.queryURL(s), /sort=started_at$/, "after an ascending column, a new one is ascending too");
    s.id = " a ";
    assert.doesNotMatch(grid.queryURL(s), /id=/, "the id filter starts at two characters");
});

test("stateQuery and stateFromQuery round-trip id, scope, status, sort, size and page", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("id=ab%26c&scope=all&status=processing&sort=-finished_at&size=50&page=3"));
    assert.deepEqual([s.id, s.scope, s.status, s.sort, s.desc, s.limit, s.offset], ["ab&c", "all", "processing", "finished_at", true, 50, 100]);
    assert.equal(grid.stateQuery(s), "?id=ab%26c&scope=all&status=processing&sort=-finished_at&size=50&page=3");
    s.id = "  ";
    assert.equal(grid.stateQuery(s), "?scope=all&status=processing&sort=-finished_at&size=50&page=3");
    s.id = " x ";
    assert.match(grid.stateQuery(s), /^\?id=x&/);
    const oldest = grid.stateFromQuery(q("sort=started_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=started_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-started_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=status"))), "?sort=status");
    assert.deepEqual(grid.stateFromQuery(q("scope=categories&status=done&sort=scope&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--status")).sort, "started_at");
    assert.equal(grid.stateFromQuery(q("scope=products&status=completed")).status, "completed");
    assert.equal(grid.stateFromQuery(q("scope=products")).scope, "products");
});

test("scopeLabel", () => {
    assert.equal(grid.scopeLabel({ scope: "all" }), "Whole catalog");
    assert.equal(grid.scopeLabel({ scope: "products", scope_params: { requested_scope: "products" } }), "Some products (asked: products)");
    assert.equal(grid.scopeLabel({ scope: "all", scope_params: { requested_scope: "since" } }), "Whole catalog (asked: changed since)");
    assert.equal(grid.scopeLabel({ scope: "all", scope_params: { requested_scope: "categories" } }), "Whole catalog (asked: categories)");
    assert.equal(grid.scopeLabel({ scope: "products", scope_params: { requested_scope: "other" } }), "Some products");
    assert.equal(grid.scopeLabel({ scope: "legacy" }), "legacy");
    assert.equal(grid.scopeLabel({}), "—");
});

test("gridHTML: columns, the error of a failed run, selects, sort heads, pager, states", () => {
    const s = grid.createState();
    s.scope = "products";
    s.status = "failed";
    const html = grid.gridHTML(s, runs(), 45, view);
    assert.match(html, /<tr><td><code>run-1<\/code><\/td><td>Some products \(asked: categories\)<\/td><td><span class="badge badge-[a-z]+">failed<\/span><br><span class="admin-muted">boom &lt;x&gt;<\/span><\/td><td>3 \/ 5<\/td><td>D:s1<\/td><td>D:f1<\/td><\/tr>/);
    assert.match(html, /<tr><td><code>run-2<\/code><\/td><td>Whole catalog<\/td><td><span class="badge badge-[a-z]+">processing<\/span><\/td><td>0 \/ 0<\/td><td>D:s2<\/td><td><\/td><\/tr>/);
    assert.match(html, /<select data-run-select="scope"><option value="">All<\/option><option value="all">Whole catalog<\/option><option value="products" selected>Some products<\/option><\/select>/);
    assert.match(html, /<select data-run-select="status"><option value="">All<\/option><option value="processing">Processing<\/option><option value="completed">Completed<\/option><option value="failed" selected>Failed<\/option><\/select>/);
    assert.match(html, /<th scope="col">ID<\/th><th scope="col">Scope<\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-run-sort="status">Status<\/button><\/th><th scope="col">Progress<\/th><th scope="col" aria-sort="descending"><button type="button" class="admin-sort-button" data-run-sort="started_at">Started<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-run-sort="finished_at">Finished<\/button><\/th>/);
    assert.match(html, /Runs 1–20 of 45/);
    assert.match(grid.gridHTML(s, [{ id: "r", status: "completed", last_error: "old" }], 1, view), /completed<\/span><\/td>/, "only a failed run shows its error");
    assert.match(grid.gridHTML(s, [{ id: "r", status: "failed" }], 1, view), /failed<\/span><\/td>/);
    s.sort = "finished_at";
    s.desc = false;
    s.offset = 20;
    s.id = 'x"y';
    const other = grid.gridHTML(s, [{ id: 'a"<b>', scope: "all" }], 45, view);
    assert.match(other, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-run-sort="finished_at">Finished<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(other, /data-run-filter="id" value="x&quot;y"/);
    assert.match(other, /<code>a&quot;&lt;b&gt;<\/code>/);
    assert.match(grid.gridHTML(s, [{ id: "r", scope: "<i>" }], 1, view), /<td>&lt;i&gt;<\/td>/);
    assert.match(other, /Runs 21–40 of 45/);
    assert.match(grid.gridHTML(s, [], 0, view), /colspan="6" class="admin-muted">No reindex runs found\./);
    assert.match(grid.gridHTML(s, [], 0, { loading: true }), /colspan="6">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { error: "x<y" }), /colspan="6" role="alert">x&lt;y</);
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: runs(), 20: [{ id: "run-3", scope: "all", status: "completed", started_at: "s3" }] },
        api: async (url) => {
            calls.push(url);
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { runs: fake.pages[offset] || [], total: 21 } };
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

test("mount: filter, selects, sort, page and size reload; focus returns to the filter", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => /run-1/.test(host.innerHTML)));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /run-3/.test(host.innerHTML)));
    assert.match(fake.calls[1], /offset=20&limit=20/);
    fake.calls.length = 0;
    const status = host.querySelector('[data-run-select="status"]');
    status.value = "failed";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0], "/admin/search/reindex?offset=0&limit=20&status=failed&sort=-started_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const scope = host.querySelector('[data-run-select="scope"]');
    scope.value = "all";
    scope.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2], "/admin/search/reindex?offset=0&limit=20&scope=all&status=failed&sort=-started_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    const id = host.querySelector('[data-run-filter="id"]');
    id.value = "ab";
    id.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.equal(fake.calls[4], "/admin/search/reindex?offset=0&limit=20&id=ab&scope=all&status=failed&sort=-started_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-run-filter="id"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    host.querySelector('[data-run-sort="finished_at"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 7));
    assert.match(fake.calls[6], /offset=0&.*sort=finished_at$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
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
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-run-filter]")));
    const input = host.querySelector('[data-run-filter="id"]');
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "ab";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1], /&id=ab&/);
});

test("mount: reads the view from the query and reports it; a page past the end goes to the last page; reload", async () => {
    const fake = fakeAPI();
    const states = [];
    const { ui } = mountGrid(fake, { query: new URLSearchParams("status=completed&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0], /offset=160&limit=20&status=completed/);
    assert.match(fake.calls[1], /offset=20&limit=20&status=completed/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?status=completed&page=2"]);
    ui.reload();
    assert.ok(await waitFor(() => fake.calls.length === 3 && states.length === 2));
    assert.match(fake.calls[2], /offset=20&/, "reload keeps the view");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, formatDate: view.formatDate, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })) });
    assert.match(host.innerHTML, /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { runs: runs(), total: 2 } });
    assert.ok(await waitFor(() => /run-1/.test(host.innerHTML)));
    pending[0].reject(new Error("late"));
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /run-1/, "a late failure does not replace the page");
    ui.reload();
    ui.reload();
    pending[3].resolve({ data: { runs: runs(), total: 2 } });
    assert.ok(await waitFor(() => /run-1/.test(host.innerHTML) && pending.length === 4));
    pending[2].resolve({ data: { runs: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /run-1/, "the older answer does not replace the page");
    ui.reload();
    pending[4].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have search reindex access\./.test(host.innerHTML)));
    ui.reload();
    pending[5].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(host.innerHTML)));
    ui.reload();
    pending[6].resolve({ data: { runs: runs(), total: 30 } });
    assert.ok(await waitFor(() => /Runs 1–20 of 30/.test(host.innerHTML)));
    ui.reload();
    pending[7].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load run history\.</.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /of 30/, "an error clears the total");
    ui.reload();
    pending[8].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load run history\.</.test(host.innerHTML) && pending.length === 9));
    ui.reload();
    pending[9].resolve({ data: { runs: runs(), total: 30 } });
    assert.ok(await waitFor(() => /of 30/.test(host.innerHTML)));
    ui.reload();
    pending[10].resolve({ error: {} });
    assert.ok(await waitFor(() => /Failed to load run history\./.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /of 30|run-1/, "an error answer clears the page");
    ui.reload();
    pending[11].resolve({ data: { runs: runs(), total: "x" } });
    assert.ok(await waitFor(() => /run-1/.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /of x|NaN/);
});

test("admin.js mounts the run history grid; the trigger reloads it", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const page = src.slice(src.indexOf("function renderSearchReindexPage("), src.indexOf("function formatCacheCount("));
    assert.match(page, /ShopandaReindexRunsGrid\.mount\(\{/);
    assert.match(page, /host: historyBox,/);
    assert.match(page, /query: new URLSearchParams\(location\.search\)/);
    assert.match(page, /if \(stopPolling\(\)\) \{\s+return;\s+\}\s+routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(page, /formatDate: formatJobTimestamp/);
    assert.match(page, /function loadHistory\(\) \{\s+runsGrid\.reload\(\);\s+\}/);
    assert.equal((page.match(/loadHistory\(\);/g) || []).length, 3, "a finished run and both immediate results reload it; mount loads the first page");
    assert.doesNotMatch(src, /reindex-history-load-more|renderReindexHistoryTable|REINDEX_HISTORY_PAGE_SIZE/);
});
