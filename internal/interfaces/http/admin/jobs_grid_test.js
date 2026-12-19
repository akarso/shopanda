"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/jobs_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d };
const F1 = "f0000000-0000-4000-8000-000000000001";
const F2 = "f0000000-0000-4000-8000-000000000002";
const P1 = "p0000000-0000-4000-8000-000000000003";
const D1 = "d0000000-0000-4000-8000-000000000004";

function jobs() {
    return [
        { id: F1, type: "email.send", status: "failed", attempts: 3, max_retries: 3, run_at: "r1", created_at: "c1" },
        { id: P1, type: "webhook.deliver", status: "pending", attempts: 0, max_retries: 5, run_at: "r2", created_at: "c2" },
        { id: D1, type: "search.reindex", status: "done", attempts: 1, run_at: "r3", created_at: "c3" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/jobs?offset=0&limit=20&sort=-created_at");
    s.id = " ab&c ";
    s.type = "a b&c";
    s.status = "failed";
    s.offset = 40;
    grid.sortBy(s, "attempts");
    assert.equal(grid.queryURL(s), "/admin/jobs?offset=0&limit=20&id=ab%26c&type=a%20b%26c&status=failed&sort=attempts");
    grid.sortBy(s, "attempts");
    assert.match(grid.queryURL(s), /sort=-attempts$/);
    grid.sortBy(s, "id");
    assert.match(grid.queryURL(s), /sort=id$/, "a new column sorts ascending");
    s.id = " a ";
    assert.doesNotMatch(grid.queryURL(s), /id=a/, "the id filter starts at two characters");
    grid.sortBy(s, "type");
    assert.match(grid.queryURL(s), /sort=type$/, "after an ascending column, a new one is ascending too");
});

test("stateQuery and stateFromQuery round-trip id, type, status, sort, size and page", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("id=ab%26c&type=+email.send+&status=failed&sort=-run_at&size=50&page=3"));
    assert.equal(s.id, "ab&c");
    assert.equal(s.type, "email.send");
    assert.equal(s.status, "failed");
    assert.equal(s.sort, "run_at");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?id=ab%26c&type=email.send&status=failed&sort=-run_at&size=50&page=3");
    s.id = "  ";
    assert.equal(grid.stateQuery(s), "?type=email.send&status=failed&sort=-run_at&size=50&page=3");
    s.id = " x ";
    assert.match(grid.stateQuery(s), /^\?id=x&/);
    const oldest = grid.stateFromQuery(q("sort=created_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=created_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-created_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=status"))), "?sort=status");
    assert.deepEqual(grid.stateFromQuery(q("status=running&sort=payload&size=7&page=1.5&type=" + "x".repeat(201))), grid.createState());
    assert.equal(grid.stateFromQuery(q("type=" + "x".repeat(200))).type.length, 200);
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--id")).sort, "created_at");
    assert.equal(grid.stateFromQuery(q("status=cancelled")).status, "cancelled");
});

test("gridHTML: columns, ticks on failed jobs only, row actions, selects, pager without a total; read-only", () => {
    const s = grid.createState();
    s.selected = [F1];
    s.status = "failed";
    s.type = "legacy.type";
    const html = grid.gridHTML(s, jobs(), Object.assign({ canWrite: true, hasNext: true, types: ["email.send", "webhook.deliver"] }, view));
    assert.match(html, new RegExp('<tr><td><input type="checkbox" data-job-row="' + F1 + '" aria-label="Select job ' + F1 + '" checked></td><td><a href="/admin/operations/jobs/' + F1 + '" data-link>' + F1 + '</a></td><td>email.send</td><td><span class="badge badge-[a-z]+">failed</span></td><td>3 / 3</td><td>D:r1</td><td>D:c1</td><td><button type="button" class="chip" data-job-action="retry" data-job-id="' + F1 + '">Retry</button></td></tr>'));
    assert.match(html, new RegExp('<tr><td></td><td><a href="/admin/operations/jobs/' + P1 + '" data-link>[^<]+</a></td><td>webhook.deliver</td><td><span class="badge badge-[a-z]+">pending</span></td><td>0 / 5</td>[\\s\\S]*?data-job-action="cancel" data-job-id="' + P1 + '">Cancel</button>'), "pending: no tick, Cancel");
    assert.match(html, /<td>1<\/td><td>D:r3<\/td><td>D:c3<\/td><td><\/td><\/tr>/, "done: no action; no max shown without one");
    assert.match(html, /<select data-job-select="type"><option value="">All<\/option><option value="legacy.type" selected>legacy.type<\/option><option value="email.send">email.send<\/option><option value="webhook.deliver">webhook.deliver<\/option><\/select>/, "a type from the address stays selectable");
    assert.match(html, /<select data-job-select="status"><option value="">All<\/option><option value="pending">Pending<\/option><option value="processing">Processing<\/option><option value="done">Done<\/option><option value="failed" selected>Failed<\/option><option value="cancelled">Cancelled<\/option><\/select>/);
    assert.match(html, /data-job-toggle aria-label="Select all failed jobs on this page" checked>/, "the only failed job is ticked");
    assert.match(html, /<th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-job-sort="id">ID<\/button><\/th><th scope="col" aria-sort="none"><button[^>]*data-job-sort="type">Type<\/button><\/th><th scope="col" aria-sort="none"><button[^>]*data-job-sort="status">Status<\/button><\/th><th scope="col" aria-sort="none"><button[^>]*data-job-sort="attempts">Attempts<\/button><\/th><th scope="col" aria-sort="none"><button[^>]*data-job-sort="run_at">Run at<\/button><\/th><th scope="col" aria-sort="descending"><button[^>]*data-job-sort="created_at">Created<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th><th scope="col">Action<\/th>/);
    assert.match(html, /data-pager-page="2">Next/, "Next is enabled");
    assert.doesNotMatch(html, /Last/, "no total: no Last");
    assert.match(html, /data-job-count>1 selected<\/span>/);
    s.type = "email.send";
    assert.equal((grid.gridHTML(s, [], Object.assign({ canWrite: true, types: ["email.send"] }, view)).match(/value="email.send"/g) || []).length, 1, "a known type is listed once");
    s.type = "legacy.type";
    s.offset = 20;
    assert.match(grid.gridHTML(s, jobs(), Object.assign({ canWrite: true }, view)), /Jobs from 21<\/span><div class="admin-pager-pages">[\s\S]*data-pager-page="1">Previous/, "page 2");
    s.offset = 0;
    assert.match(html, /<button type="button" data-job-retry>Retry selected<\/button>/);
    assert.match(grid.gridHTML(s, jobs(), Object.assign({ canWrite: true, hasNext: false }, view)), /data-pager-page="2" disabled>Next/, "last page: Next is off");

    s.selected = [F1, F2];
    s.sort = "type";
    s.desc = false;
    s.id = 'x"y';
    const two = grid.gridHTML(s, jobs().concat([{ id: F2, type: 't<1>', status: "failed", attempts: 1, max_retries: 3 }]), Object.assign({ canWrite: true }, view));
    assert.match(two, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-job-sort="type">Type<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(two, /data-job-filter="id" value="x&quot;y"/);
    assert.match(two, /<td>t&lt;1&gt;<\/td>/);
    s.selected = [F2];
    assert.match(grid.gridHTML(s, jobs().concat([{ id: F2, status: "failed" }]), Object.assign({ canWrite: true }, view)), /data-job-toggle aria-label="Select all failed jobs on this page" data-indeterminate="1">/);
    assert.match(grid.gridHTML(s, [{ id: 'a"b', status: "failed" }], Object.assign({ canWrite: true }, view)), /data-job-row="a&quot;b"[\s\S]*href="\/admin\/operations\/jobs\/a%22b"[\s\S]*<td>0<\/td>/);
    s.selected = [];
    const none = grid.gridHTML(s, jobs().slice(1), Object.assign({ canWrite: true }, view));
    assert.match(none, /data-job-toggle aria-label="Select all failed jobs on this page" disabled>/, "no failed jobs: nothing to tick");
    assert.match(none, /data-job-retry disabled>/);
    assert.match(none, /data-job-clear disabled>/);
    assert.match(grid.gridHTML(s, [], Object.assign({ canWrite: true }, view)), /colspan="8" class="admin-muted">No jobs found\./);
    s.offset = 20;
    assert.match(grid.gridHTML(s, [], Object.assign({ canWrite: true }, view)), /colspan="8" class="admin-muted">No jobs on this page\./);
    const ro = grid.gridHTML(s, jobs(), Object.assign({ canWrite: false }, view));
    assert.doesNotMatch(ro, /data-job-row|data-job-retry|data-job-toggle|data-job-action/);
    assert.match(grid.gridHTML(s, [], { canWrite: false }), /colspan="7" class="admin-muted">/);
    assert.match(grid.gridHTML(s, [], { canWrite: false, loading: true }), /colspan="7">Loading…/);
    assert.match(grid.gridHTML(s, [], { canWrite: false, error: "x<y" }), /colspan="7" role="alert">x&lt;y</);
});

test("refusalText and doneText", () => {
    assert.equal(grid.refusalText({ error: { message: "2 jobs could not be retried; nothing was changed", details: { rows: [{ job_id: "j1", message: "job is done, not failed" }, { job_id: "j2", message: "job not found" }] } } }),
        "2 jobs could not be retried; nothing was changed j1: job is done, not failed; j2: job not found.");
    assert.equal(grid.refusalText(null), "Jobs could not be retried.");
    assert.equal(grid.refusalText({ error: { message: "boom", details: { rows: [] } } }), "boom");
    assert.equal(grid.refusalText({ error: { message: "boom" } }), "boom");
    assert.equal(grid.doneText(1), "Retried 1 job.");
    assert.equal(grid.doneText(2), "Retried 2 jobs.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { retried: 2, job_ids: [F1, F2] } },
        rowResponse: { data: { status: "pending" } },
        types: { data: { types: ["email.send"] } },
        pages: { 0: jobs(), 20: [{ id: F2, type: "email.send", status: "failed", attempts: 2, max_retries: 3 }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (url === "/admin/jobs/types") {
                return fake.types;
            }
            if (options && options.method === "POST") {
                if (fake.postThrows) {
                    throw new Error("net");
                }
                return url === "/admin/jobs/batch" ? fake.postResponse : fake.rowResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { jobs: fake.pages[offset] || [], has_more: offset === 0 } };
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

function tick(host, id) {
    const box = host.querySelector('[data-job-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

const msg = (host) => host.querySelector("[data-job-msg]").innerHTML;
const posts = (fake) => fake.calls.filter((c) => c.method === "POST");
const lists = (fake) => fake.calls.filter((c) => c.method === "GET" && c.url !== "/admin/jobs/types");

test("mount: types fill the select; ticks stay across pages; one POST; the selection clears and the page reloads", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]') && /<option value="email.send">/.test(host.querySelector("[data-job-grid]").innerHTML)));
    tick(host, F1);
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F2 + '"]')));
    assert.match(lists(fake)[1].url, /offset=20&limit=20/);
    tick(host, F2);
    assert.deepEqual(ui.state.selected, [F1, F2]);
    host.querySelector("[data-job-retry]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Retried 2 jobs\./.test(msg(host))));
    assert.deepEqual(posts(fake)[0], { url: "/admin/jobs/batch", method: "POST", body: { job_ids: [F1, F2], action: "retry" } });
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
    assert.equal(fake.calls.filter((c) => c.url === "/admin/jobs/types").length, 1, "types load once");
});

test("mount: a refusal keeps the selection and names the jobs; errors; Clear and the header tick", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    tick(host, F1);
    fake.postResponse = { error: { message: "1 job could not be retried; nothing was changed", details: { rows: [{ job_id: F1, message: "job is pending, not failed" }] } } };
    const before = lists(fake).length;
    host.querySelector("[data-job-retry]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /not failed/.test(msg(host))));
    assert.match(msg(host), new RegExp(F1 + ": job is pending, not failed\\."));
    assert.deepEqual(ui.state.selected, [F1]);
    await new Promise((r) => setImmediate(r));
    assert.equal(lists(fake).length, before, "a refusal does not reload");

    let release;
    fake.postResponse = new Promise((r) => { release = r; });
    host.querySelector("[data-job-retry]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 2));
    assert.equal(msg(host), "", "the old message goes while the retry runs");
    release(null);
    assert.ok(await waitFor(() => /Jobs could not be retried\./.test(msg(host))));

    fake.postThrows = true;
    host.querySelector("[data-job-retry]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Nothing was changed\./.test(msg(host))));

    host.querySelector("[data-job-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    assert.equal(host.querySelector('[data-job-row="' + F1 + '"]').checked, false);
    const head = host.querySelector("[data-job-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, [F1], "the header ticks the failed jobs only");
    const again = host.querySelector("[data-job-toggle]");
    again.checked = false;
    again.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, []);
});

test("mount: the indeterminate header", async () => {
    const fake = fakeAPI();
    fake.pages[0] = jobs().concat([{ id: F2, type: "x", status: "failed" }]);
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F2 + '"]')));
    tick(host, F1);
    assert.equal(host.querySelector("[data-job-toggle]").indeterminate, true);
    tick(host, F2);
    assert.ok(!host.querySelector("[data-job-toggle]").indeterminate);
});

test("mount: row Retry and Cancel post and reload; a refused one shows the message", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-action="retry"]')));
    tick(host, F1);
    host.querySelector('[data-job-action="retry"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 1 && lists(fake).length === 2));
    assert.equal(posts(fake)[0].url, "/admin/jobs/" + encodeURIComponent(F1) + "/retry");
    assert.deepEqual(ui.state.selected, [], "a retried job leaves the selection");
    await waitFor(() => host.querySelector('[data-job-action="cancel"]'));
    host.querySelector('[data-job-action="cancel"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 2 && lists(fake).length === 3));
    assert.equal(posts(fake)[1].url, "/admin/jobs/" + P1 + "/cancel");

    tick(host, F1);
    fake.rowResponse = { error: { message: "job is processing, not pending" } };
    await waitFor(() => host.querySelector('[data-job-action="cancel"]'));
    const btn = host.querySelector('[data-job-action="cancel"]');
    btn.dispatchEvent({ type: "click" });
    assert.equal(btn.disabled, true, "busy while it runs");
    assert.ok(await waitFor(() => /job is processing, not pending/.test(msg(host))));
    assert.equal(btn.disabled, false);
    assert.equal(lists(fake).length, 3, "a refusal does not reload");
    assert.deepEqual(ui.state.selected, [F1]);
    fake.rowResponse = { error: {} };
    host.querySelector('[data-job-action="retry"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Retry failed\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, [F1], "a failed retry keeps the tick");
    host.querySelector('[data-job-action="cancel"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Cancel failed\./.test(msg(host))));
    let release;
    fake.rowResponse = new Promise((r) => { release = r; });
    host.querySelector('[data-job-action="cancel"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 6));
    assert.equal(msg(host), "", "the old message goes while the action runs");
    release({ error: {} });
    assert.ok(await waitFor(() => /Cancel failed\./.test(msg(host))));
    fake.postThrows = true;
    host.querySelector('[data-job-action="retry"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Retry failed\./.test(msg(host))));
    const c = host.querySelector('[data-job-action="cancel"]');
    c.dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Cancel failed\./.test(msg(host)) && c.disabled === false));
});

test("mount: the row action URL encodes the id", async () => {
    const fake = fakeAPI();
    fake.pages[0] = [{ id: "x/y", type: "t", status: "failed" }];
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-action="retry"]')));
    host.querySelector('[data-job-action="retry"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 1));
    assert.equal(posts(fake)[0].url, "/admin/jobs/x%2Fy/retry");
});

test("mount: filter, selects, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F2 + '"]')));
    fake.calls.length = 0;
    const status = host.querySelector('[data-job-select="status"]');
    status.value = "failed";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/jobs?offset=0&limit=20&status=failed&sort=-created_at");
    await waitFor(() => host.querySelector('[data-job-select="type"]'));
    const type = host.querySelector('[data-job-select="type"]');
    type.value = "email.send";
    type.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.equal(fake.calls[1].url, "/admin/jobs?offset=0&limit=20&type=email.send&status=failed&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    const id = host.querySelector('[data-job-filter="id"]');
    id.value = "f00";
    id.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.equal(fake.calls[3].url, "/admin/jobs?offset=0&limit=20&id=f00&type=email.send&status=failed&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-job-filter="id"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-job-sort="status"]'));
    host.querySelector('[data-job-sort="status"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4].url, /offset=0&.*sort=status$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.match(fake.calls[5].url, /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => lists(fake).length === 1 && host.querySelector("[data-job-filter]")));
    const input = host.querySelector('[data-job-filter="id"]');
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "ab";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => lists(fake).length === 2));
    assert.match(lists(fake)[1].url, /&id=ab&/);
});

test("mount: reads the view from the query and reports it after each load", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("status=failed&page=2"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => states.length === 1));
    assert.match(lists(fake)[0].url, /^\/admin\/jobs\?offset=20&limit=20&status=failed&/);
    assert.deepEqual(states, ["?status=failed&page=2"]);
    await waitFor(() => host.querySelector('[data-job-select="status"]'));
    const status = host.querySelector('[data-job-select="status"]');
    status.value = "";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "");
});

test("mount: errors; a late answer is dropped; types arriving first keep Loading; no types keeps All", async () => {
    installPickerDOM();
    const pending = [];
    let typesResolve;
    const host = document.createElement("div");
    const ui = grid.mount({
        host, canWrite: true, formatDate: view.formatDate,
        api: (url) => url === "/admin/jobs/types" ? new Promise((r) => { typesResolve = r; }) : new Promise((resolve, reject) => pending.push({ resolve, reject }))
    });
    const box = () => host.querySelector("[data-job-grid]").innerHTML;
    assert.match(box(), /Loading…/);
    typesResolve({ error: { code: "forbidden" } });
    await new Promise((r) => setTimeout(r, 5));
    assert.match(box(), /Loading…/, "the types answer does not hide Loading");
    assert.match(box(), /<select data-job-select="type"><option value="" selected>All<\/option><\/select>/);
    ui.reload();
    pending[1].resolve({ data: { jobs: jobs(), has_more: false } });
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    pending[0].resolve({ data: { jobs: [] } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-job-row="' + F1 + '"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have jobs access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load jobs\.</.test(box())));
    assert.equal(host.querySelector("[data-job-row]"), null, "an error clears the rows");
    assert.match(box(), /data-job-toggle aria-label="Select all failed jobs on this page" disabled>/, "and the header tick");
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load jobs\.</.test(box()) && pending.length === 6));
    ui.reload();
    ui.reload();
    pending[7].resolve({ data: { jobs: jobs() } });
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    pending[6].reject(new Error("late"));
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(box(), /role="alert"/, "a late failure is dropped");
    ui.reload();
    pending[8].resolve({ data: { jobs: jobs() } });
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    assert.doesNotMatch(box(), /role="alert"/, "a good answer clears the error");
    assert.match(box(), /data-pager-page="2" disabled>Next/, "has_more missing: no next page");
});

test("mount: types that are not a list keep All", async () => {
    const fake = fakeAPI();
    fake.types = { data: { types: "email.send" } };
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.querySelector("[data-job-grid]").innerHTML, /<select data-job-select="type"><option value="" selected>All<\/option><\/select>/);
});

test("mount: types that fail keep All", async () => {
    const fake = fakeAPI();
    fake.types = Promise.reject(new Error("net"));
    fake.types.catch(() => {});
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.querySelector("[data-job-grid]").innerHTML, /<select data-job-select="type"><option value="" selected>All<\/option><\/select>/);
});

test("admin.js mounts the jobs grid", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderJobsGrid("), src.indexOf("function formatJobTimestamp("));
    assert.match(render, /userHasPermission\("jobs\.read"\)/);
    assert.match(render, /ShopandaJobsGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("jobs\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatDate: formatJobTimestamp/);
    assert.doesNotMatch(src, /jobs-load-more|renderJobsMoreControl|JOBS_PAGE_SIZE/);
});

test("mount: a failed load after a good page clears its rows", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({
        host, canWrite: true, formatDate: view.formatDate,
        api: (url) => url === "/admin/jobs/types" ? Promise.resolve({ data: { types: [] } }) : new Promise((resolve, reject) => pending.push({ resolve, reject }))
    });
    pending[0].resolve({ data: { jobs: jobs(), has_more: true } });
    assert.ok(await waitFor(() => host.querySelector('[data-job-row="' + F1 + '"]')));
    ui.reload();
    pending[1].reject(new Error("net"));
    const box = () => host.querySelector("[data-job-grid]").innerHTML;
    assert.ok(await waitFor(() => /Failed to load jobs\./.test(box())));
    assert.match(box(), /data-job-toggle aria-label="Select all failed jobs on this page" disabled>/);
    assert.match(box(), /data-pager-page="2" disabled>Next/);
});
