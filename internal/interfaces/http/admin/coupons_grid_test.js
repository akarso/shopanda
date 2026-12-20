"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/coupons_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d };

function coupons() {
    return [
        { id: "c1", code: "SAVE<10>", promotion_id: "p1", promotion_name: "Spring <Sale>", usage_count: 3, usage_limit: 100, active: true, created_at: "2026-03-01", updated_at: "2026-04-01" },
        { id: "c2", code: "", promotion_id: "p2", promotion_name: "", usage_limit: 0, active: false, created_at: "2026-02-01", updated_at: "2026-02-02" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/coupons?offset=0&limit=20&sort=-created_at");
    s.code = " a&b ";
    s.active = "false";
    s.offset = 40;
    grid.sortBy(s, "usage_count");
    assert.equal(grid.queryURL(s), "/admin/coupons?offset=0&limit=20&code=a%26b&active=false&sort=usage_count");
    grid.sortBy(s, "usage_count");
    assert.match(grid.queryURL(s), /sort=-usage_count$/);
    grid.sortBy(s, "created_at");
    assert.match(grid.queryURL(s), /sort=created_at$/, "a new column sorts ascending");
    grid.sortBy(s, "usage_count");
    assert.match(grid.queryURL(s), /sort=usage_count$/, "from an ascending column too");
    s.code = "a";
    assert.doesNotMatch(grid.queryURL(s), /code=/, "the code filter starts at two characters");
});

test("stateQuery and stateFromQuery: the default view is no query; others round-trip; bad values keep defaults", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("code=save&active=true&sort=-usage_count&size=50&page=3"));
    assert.equal(s.code, "save");
    assert.equal(s.active, "true");
    assert.equal(s.sort, "usage_count");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?code=save&active=true&sort=-usage_count&size=50&page=3");
    assert.equal(grid.queryURL(s), "/admin/coupons?offset=100&limit=50&code=save&active=true&sort=-usage_count");
    const oldest = grid.stateFromQuery(q("sort=created_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=created_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-created_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=usage_count"))), "?sort=usage_count");
    assert.deepEqual(grid.stateFromQuery(q("active=yes&sort=code&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--usage_count")).sort, "created_at");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("code=%20"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("code=%20ab%20"))), "?code=ab");
});

test("gridHTML: ticks, code link, promotion, uses, status, dates, sort heads, bar; read-only", () => {
    const s = grid.createState();
    s.selected = ["c1"];
    s.active = "true";
    const html = grid.gridHTML(s, coupons(), 45, Object.assign({ canWrite: true }, view));
    assert.match(html, /data-coupon-row="c1" aria-label="Select coupon SAVE&lt;10&gt;" checked>/);
    assert.match(html, /data-coupon-row="c2" aria-label="Select coupon c2">/);
    assert.match(html, /<a href="\/admin\/marketing\/coupons\/c1" data-link><code>SAVE&lt;10&gt;<\/code><\/a>/);
    assert.match(html, /<td>Spring &lt;Sale&gt;<\/td><td>3 \/ 100<\/td>/);
    assert.match(html, /<td>p2<\/td><td>0 \/ ∞<\/td>/, "no name: the promotion id; no limit: ∞");
    assert.match(html, /<td><span class="badge badge-[a-z]+">active<\/span><\/td><td>D:2026-03-01<\/td><td>D:2026-04-01<\/td>/);
    assert.match(html, /<td><span class="badge badge-[a-z]+">inactive<\/span><\/td>/);
    assert.match(html, /<th scope="col">Code<\/th><th scope="col">Promotion<\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-coupon-sort="usage_count">Uses<\/button>/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-coupon-sort="created_at">Created<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /<option value="true" selected>Active<\/option>/);
    assert.match(html, /data-coupon-page-toggle aria-label="Select all coupons on this page" data-indeterminate="1">/);
    assert.match(html, /Coupons 1–20 of 45/);
    assert.match(html, /aria-label="Coupon pages"/);
    assert.match(html, /data-coupon-count>1 selected<\/span>/);
    assert.match(html, /<button type="button" data-coupon-batch="activate">Activate selected<\/button>/);
    assert.match(html, /class="admin-button-danger" data-coupon-batch="deactivate">Deactivate selected/);
    assert.match(html, /class="admin-button-danger" data-coupon-batch="delete">Delete selected/);
    assert.match(grid.gridHTML(s, [{ id: "c3", promotion_id: "", usage_limit: 0 }], 1, Object.assign({ canWrite: true }, view)), /<td>—<\/td>/);
    s.selected = ["c1", "c2"];
    s.sort = "usage_count";
    s.desc = false;
    s.offset = 20;
    const all = grid.gridHTML(s, coupons(), 45, Object.assign({ canWrite: true }, view));
    assert.match(all, /data-coupon-page-toggle aria-label="Select all coupons on this page" checked>/);
    assert.match(all, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-coupon-sort="usage_count">Uses<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(all, /Coupons 21–40 of 45/);
    s.selected = [];
    const none = grid.gridHTML(s, coupons(), 2, Object.assign({ canWrite: true }, view));
    assert.match(none, /data-coupon-batch="activate" disabled>/);
    assert.match(none, /data-coupon-batch="deactivate" disabled>/);
    assert.match(none, /data-coupon-batch="delete" disabled>/);
    assert.match(none, /data-coupon-clear disabled>/);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ canWrite: true }, view)), /data-coupon-page-toggle aria-label="Select all coupons on this page" disabled>[\s\S]*colspan="7" class="admin-muted">No coupons found\./);
    const ro = grid.gridHTML(s, coupons(), 2, Object.assign({ canWrite: false }, view));
    assert.doesNotMatch(ro, /data-coupon-row|data-coupon-batch|data-coupon-page-toggle/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false }), /colspan="6" class="admin-muted">No coupons found\./);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, loading: true }), /colspan="6">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, error: "x<y" }), /colspan="6" role="alert">x&lt;y</);
});

test("refusalText names coupons by code; doneText", () => {
    assert.equal(grid.refusalText({ error: { message: "2 coupons could not be changed; nothing was changed", details: { rows: [{ coupon_id: "c1", message: "coupon not found" }, { coupon_id: "zz", message: "invalid coupon id" }] } } }, { c1: "SAVE10" }),
        "2 coupons could not be changed; nothing was changed SAVE10: coupon not found; zz: invalid coupon id.");
    assert.equal(grid.refusalText(null, {}), "Coupons could not be changed. Nothing was changed.");
    assert.equal(grid.refusalText({ error: { message: "boom" } }, {}), "boom");
    assert.equal(grid.refusalText({ error: { message: "boom", details: { rows: [] } } }, {}), "boom");
    assert.equal(grid.doneText("activate", 1), "Activated 1 coupon.");
    assert.equal(grid.doneText("deactivate", 3), "Deactivated 3 coupons.");
    assert.equal(grid.doneText("delete", 2), "Deleted 2 coupons.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { changed: 2, coupon_ids: ["c1", "c9"] } },
        pages: { 0: coupons(), 20: [{ id: "c9", code: "LATE", promotion_name: "Late", usage_limit: 0, active: true, created_at: "2025-01-01", updated_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                if (fake.postThrows) {
                    throw new Error("net");
                }
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { coupons: fake.pages[offset] || [], total: 21 } };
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
    const box = host.querySelector('[data-coupon-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-coupon-msg]").innerHTML;
}

test("mount: ticks stay across pages; delete asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(answer); } });
    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c1"]')));
    tick(host, "c1");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    tick(host, "c9");
    assert.deepEqual(ui.state.selected, ["c1", "c9"]);
    assert.match(host.querySelector("[data-coupon-count]").innerHTML, /2 selected/);

    host.querySelector('[data-coupon-batch="delete"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Delete 2 coupons? This cannot be undone. Orders keep the codes they used.");
    assert.deepEqual(asked[0][1], { confirmLabel: "Delete", cancelLabel: "Cancel", danger: true });
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector('[data-coupon-batch="delete"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.some((c) => c.method === "POST")));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/coupons/batch");
    assert.deepEqual(post.body, { coupon_ids: ["c1", "c9"], action: "delete" });
    assert.ok(await waitFor(() => /Deleted 2 coupons\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: deactivate asks; activate does not; a refusal keeps the selection and names the code; header toggle and clear", async () => {
    const fake = fakeAPI();
    const asked = [];
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(true); } });
    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c1"]')));
    tick(host, "c1");
    assert.equal(host.querySelector("[data-coupon-page-toggle]").indeterminate, true);
    host.querySelector('[data-coupon-batch="deactivate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Deactivated 1 coupon\./.test(msg(host))));
    assert.deepEqual(asked, [["Deactivate 1 coupon? Shoppers can no longer use these codes.", { confirmLabel: "Deactivate", cancelLabel: "Cancel", danger: true }]]);
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { coupon_ids: ["c1"], action: "deactivate" });

    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c1"]')));
    tick(host, "c1");
    fake.postResponse = { error: { message: "1 coupon could not be changed; nothing was changed", details: { rows: [{ coupon_id: "c1", message: "coupon not found" }] } } };
    host.querySelector('[data-coupon-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /coupon not found/.test(msg(host))), msg(host));
    assert.match(msg(host), /SAVE&lt;10&gt;: coupon not found/);
    assert.equal(asked.length, 1, "activate does not ask");
    assert.deepEqual(ui.state.selected, ["c1"]);

    host.querySelector("[data-coupon-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    const head = host.querySelector("[data-coupon-page-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["c1", "c2"]);
    const again = host.querySelector("[data-coupon-page-toggle]");
    again.checked = false;
    again.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, []);

    tick(host, "c2");
    fake.postThrows = true;
    host.querySelector('[data-coupon-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Coupons could not be changed\. Nothing was changed\./.test(msg(host))));
});

test("mount: filter, select, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c9"]')));
    fake.calls.length = 0;
    const active = host.querySelector('[data-coupon-select="active"]');
    active.value = "false";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/coupons?offset=0&limit=20&active=false&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const code = host.querySelector("[data-coupon-filter]");
    code.value = "sav";
    code.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2].url, "/admin/coupons?offset=0&limit=20&code=sav&active=false&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector("[data-coupon-filter]")), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    await waitFor(() => host.querySelector('[data-coupon-sort="usage_count"]'));
    host.querySelector('[data-coupon-sort="usage_count"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4].url, /offset=0&.*sort=usage_count$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.match(fake.calls[5].url, /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: without a confirm, delete runs at once", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c1"]')));
    tick(host, "c1");
    host.querySelector('[data-coupon-batch="delete"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Deleted 1 coupon\./.test(msg(host))));
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { coupon_ids: ["c1"], action: "delete" });
});

test("mount: read-only shows no ticks or batch bar", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake, { canWrite: false });
    assert.ok(await waitFor(() => host.querySelector("[data-link]")));
    assert.equal(host.querySelector("[data-coupon-row]"), null);
    assert.equal(host.querySelector("[data-coupon-batch]"), null);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector("[data-coupon-filter]");
    input.value = "s";
    input.dispatchEvent({ type: "input" });
    input.value = "sa";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /&code=sa&/);
});

test("mount: reads the view from the query and reports it after each load; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("code=sa&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/coupons\?offset=160&limit=20&code=sa&/);
    assert.match(fake.calls[1].url, /^\/admin\/coupons\?offset=20&limit=20&code=sa&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?code=sa&page=2"]);
    await waitFor(() => host.querySelector('[data-coupon-select="active"]'));
    const active = host.querySelector('[data-coupon-select="active"]');
    active.value = "true";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?code=sa&active=true");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), canWrite: true, formatDate: view.formatDate });
    const box = () => host.querySelector("[data-coupon-grid]").innerHTML;
    assert.match(box(), /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { coupons: coupons(), total: 2 } });
    assert.ok(await waitFor(() => host.querySelector('[data-coupon-row="c1"]')));
    pending[0].resolve({ data: { coupons: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-coupon-row="c1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have products access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load coupons\.</.test(box())));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load coupons\.</.test(box()) && pending.length === 6));
});

test("admin.js mounts the coupons grid", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderCouponsGrid("), src.indexOf("function renderCouponCreate("));
    assert.match(render, /ShopandaCouponsGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("products\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatDate: formatDate,\s+confirm: confirmAdmin/);
    assert.doesNotMatch(src, /admin\/coupons\?offset=0&limit=50/);
});
