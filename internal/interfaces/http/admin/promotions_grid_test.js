"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/promotions_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d, discount: (p) => "<b>" + p.action_type + "</b>" };

function promotions() {
    return [
        { id: "p1", name: "Summer <Sale>", type: "cart", action_type: "percentage", active: true, start_at: "2026-06-01T00:00:00Z", end_at: "2026-08-31T00:00:00Z", updated_at: "2026-05-01" },
        { id: "p2", name: "", type: "catalog<x>", action_type: "fixed", active: false, updated_at: "2026-04-01" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/promotions?offset=0&limit=20&sort=-created_at");
    s.name = " a&b ";
    s.active = "false";
    s.window = "scheduled";
    s.offset = 40;
    grid.sortBy(s, "end_at");
    assert.equal(grid.queryURL(s), "/admin/promotions?offset=0&limit=20&name=a%26b&active=false&window=scheduled&sort=end_at");
    grid.sortBy(s, "end_at");
    assert.match(grid.queryURL(s), /sort=-end_at$/);
    grid.sortBy(s, "name");
    assert.match(grid.queryURL(s), /sort=name$/, "a new column sorts ascending");
    grid.sortBy(s, "start_at");
    assert.match(grid.queryURL(s), /sort=start_at$/, "from an ascending column too");
    s.name = "a";
    assert.doesNotMatch(grid.queryURL(s), /name=/, "the name filter starts at two characters");
});

test("stateQuery and stateFromQuery: the default view is no query; others round-trip; bad values keep defaults", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("name=summer&active=true&when=expired&sort=-start_at&size=50&page=3"));
    assert.equal(s.name, "summer");
    assert.equal(s.active, "true");
    assert.equal(s.window, "expired");
    assert.equal(s.sort, "start_at");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?name=summer&active=true&when=expired&sort=-start_at&size=50&page=3");
    assert.equal(grid.queryURL(s), "/admin/promotions?offset=100&limit=50&name=summer&active=true&window=expired&sort=-start_at");
    assert.deepEqual(grid.stateFromQuery(q("active=yes&when=past&sort=priority&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=name")).desc, false);
    assert.equal(grid.stateFromQuery(q("sort=--name")).sort, "created_at");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("name=%20"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("name=%20ab%20"))), "?name=ab");
});

test("gridHTML: ticks, name link, type, discount, status, dates or Now / Never, sort heads, bar; read-only", () => {
    const s = grid.createState();
    s.selected = ["p1"];
    s.active = "true";
    const html = grid.gridHTML(s, promotions(), 45, Object.assign({ canWrite: true }, view));
    assert.match(html, /data-promo-row="p1" aria-label="Select promotion Summer &lt;Sale&gt;" checked>/);
    assert.match(html, /data-promo-row="p2" aria-label="Select promotion p2">/);
    assert.match(html, /<a href="\/admin\/marketing\/promotions\/p1" data-link>Summer &lt;Sale&gt;<\/a>/);
    assert.match(html, /<td>catalog&lt;x&gt;<\/td>/);
    assert.match(html, /<td><b>percentage<\/b><\/td>/, "the discount summary is the caller's HTML");
    assert.match(html, /<td><span class="badge badge-[a-z]+">active<\/span><\/td>/);
    assert.match(html, /<td><span class="badge badge-[a-z]+">inactive<\/span><\/td>/);
    assert.match(html, /<td>D:2026-06-01T00:00:00Z<\/td><td>D:2026-08-31T00:00:00Z<\/td><td>D:2026-05-01<\/td>/);
    assert.match(html, /<td><span class="admin-muted">Now<\/span><\/td><td><span class="admin-muted">Never<\/span><\/td>/);
    assert.match(html, /aria-sort="none"><button type="button" class="admin-sort-button" data-promo-sort="name">Name<\/button>/);
    assert.match(html, /data-promo-sort="start_at">Starts</);
    assert.match(html, /data-promo-sort="end_at">Ends</);
    assert.match(html, /<option value="true" selected>Active<\/option>/);
    assert.match(html, /<option value="" selected>Any time<\/option>/);
    assert.match(html, /data-promo-page-toggle aria-label="Select all promotions on this page" data-indeterminate="1">/);
    assert.match(html, /Promotions 1–20 of 45/);
    assert.match(html, /aria-label="Promotion pages"/);
    assert.match(html, /data-promo-count>1 selected<\/span>/);
    assert.match(html, /<button type="button" data-promo-batch="activate">Activate selected<\/button>/);
    assert.match(html, /class="admin-button-danger" data-promo-batch="deactivate">Deactivate selected/);
    s.selected = ["p1", "p2"];
    s.sort = "name";
    s.desc = false;
    s.offset = 20;
    const all = grid.gridHTML(s, promotions(), 45, Object.assign({ canWrite: true }, view));
    assert.match(all, /data-promo-page-toggle aria-label="Select all promotions on this page" checked>/);
    assert.match(all, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-promo-sort="name">Name<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(all, /Promotions 21–40 of 45/);
    s.selected = [];
    const none = grid.gridHTML(s, promotions(), 2, Object.assign({ canWrite: true }, view));
    assert.match(none, /data-promo-batch="activate" disabled>/);
    assert.match(none, /data-promo-clear disabled>/);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ canWrite: true }, view)), /data-promo-page-toggle aria-label="Select all promotions on this page" disabled>[\s\S]*colspan="8" class="admin-muted">No promotions found\./);
    const ro = grid.gridHTML(s, promotions(), 2, Object.assign({ canWrite: false }, view));
    assert.doesNotMatch(ro, /data-promo-row|data-promo-batch|data-promo-page-toggle/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false }), /colspan="7" class="admin-muted">No promotions found\./);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, loading: true }), /colspan="7">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, error: "x<y" }), /colspan="7" role="alert">x&lt;y</);
});

test("refusalText names promotions; doneText", () => {
    assert.equal(grid.refusalText({ error: { message: "2 promotions could not be changed; nothing was changed", details: { rows: [{ promotion_id: "p1", message: "promotion not found" }, { promotion_id: "zz", message: "invalid promotion id" }] } } }, { p1: "Summer" }),
        "2 promotions could not be changed; nothing was changed Summer: promotion not found; zz: invalid promotion id.");
    assert.equal(grid.refusalText(null, {}), "Promotions could not be changed. Nothing was changed.");
    assert.equal(grid.refusalText({ error: { message: "boom" } }, {}), "boom");
    assert.equal(grid.refusalText({ error: { message: "boom", details: { rows: [] } } }, {}), "boom");
    assert.equal(grid.doneText("activate", 1), "Activated 1 promotion.");
    assert.equal(grid.doneText("deactivate", 3), "Deactivated 3 promotions.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { changed: 2, promotion_ids: ["p1", "p9"] } },
        pages: { 0: promotions(), 20: [{ id: "p9", name: "Late", type: "cart", action_type: "fixed", active: true, updated_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                if (fake.postThrows) {
                    throw new Error("net");
                }
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { promotions: fake.pages[offset] || [], total: 21 } };
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount(Object.assign({ host, api: fake.api, canWrite: true, formatDate: view.formatDate, discount: view.discount, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, ui };
}

function tick(host, id) {
    const box = host.querySelector('[data-promo-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-promo-msg]").innerHTML;
}

test("mount: ticks stay across pages; deactivate asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(answer); } });
    assert.ok(await waitFor(() => host.querySelector('[data-promo-row="p1"]')));
    tick(host, "p1");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-promo-row="p9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    tick(host, "p9");
    assert.deepEqual(ui.state.selected, ["p1", "p9"]);
    assert.match(host.querySelector("[data-promo-count]").innerHTML, /2 selected/);

    host.querySelector('[data-promo-batch="deactivate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Deactivate 2 promotions? Their discounts stop applying at once.");
    assert.deepEqual(asked[0][1], { confirmLabel: "Deactivate", cancelLabel: "Cancel", danger: true });
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector('[data-promo-batch="deactivate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.some((c) => c.method === "POST")));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/promotions/batch");
    assert.deepEqual(post.body, { promotion_ids: ["p1", "p9"], action: "deactivate" });
    assert.ok(await waitFor(() => /Deactivated 2 promotions\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: activate does not ask; a refusal keeps the selection and names the promotion; header toggle and clear", async () => {
    const fake = fakeAPI();
    let asked = 0;
    const { host, ui } = mountGrid(fake, { confirm: () => { asked++; return Promise.resolve(true); } });
    assert.ok(await waitFor(() => host.querySelector('[data-promo-row="p1"]')));
    tick(host, "p1");
    assert.equal(host.querySelector("[data-promo-page-toggle]").indeterminate, true);
    fake.postResponse = { error: { message: "1 promotion could not be changed; nothing was changed", details: { rows: [{ promotion_id: "p1", message: "promotion not found" }] } } };
    host.querySelector('[data-promo-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /promotion not found/.test(msg(host))), msg(host));
    assert.match(msg(host), /Summer &lt;Sale&gt;: promotion not found/);
    assert.equal(asked, 0);
    assert.deepEqual(ui.state.selected, ["p1"]);
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { promotion_ids: ["p1"], action: "activate" });

    host.querySelector("[data-promo-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    const head = host.querySelector("[data-promo-page-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["p1", "p2"]);
    const again = host.querySelector("[data-promo-page-toggle]");
    again.checked = false;
    again.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, []);

    tick(host, "p2");
    fake.postThrows = true;
    host.querySelector('[data-promo-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Promotions could not be changed\. Nothing was changed\./.test(msg(host))));
});

test("mount: filters, selects, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-promo-row="p9"]')));
    fake.calls.length = 0;
    const active = host.querySelector('[data-promo-select="active"]');
    active.value = "false";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/promotions?offset=0&limit=20&active=false&sort=-created_at");
    await waitFor(() => host.querySelector('[data-promo-select="window"]'));
    const when = host.querySelector('[data-promo-select="window"]');
    when.value = "current";
    when.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    const name = host.querySelector("[data-promo-filter]");
    name.value = "sum";
    name.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.equal(fake.calls[3].url, "/admin/promotions?offset=0&limit=20&name=sum&active=false&window=current&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector("[data-promo-filter]")), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    await waitFor(() => host.querySelector('[data-promo-sort="name"]'));
    host.querySelector('[data-promo-sort="name"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.match(fake.calls[5].url, /offset=0&.*sort=name$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 7));
    assert.match(fake.calls[6].url, /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: read-only shows no ticks or batch bar", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake, { canWrite: false });
    assert.ok(await waitFor(() => host.querySelector("[data-link]")));
    assert.equal(host.querySelector("[data-promo-row]"), null);
    assert.equal(host.querySelector("[data-promo-batch]"), null);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector("[data-promo-filter]");
    input.value = "s";
    input.dispatchEvent({ type: "input" });
    input.value = "su";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /&name=su&/);
});

test("mount: reads the view from the query and reports it after each load; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("name=su&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/promotions\?offset=160&limit=20&name=su&/);
    assert.match(fake.calls[1].url, /^\/admin\/promotions\?offset=20&limit=20&name=su&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?name=su&page=2"]);
    await waitFor(() => host.querySelector('[data-promo-select="window"]'));
    const when = host.querySelector('[data-promo-select="window"]');
    when.value = "expired";
    when.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?name=su&when=expired");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), canWrite: true, formatDate: view.formatDate, discount: view.discount });
    const box = () => host.querySelector("[data-promo-grid]").innerHTML;
    assert.match(box(), /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { promotions: promotions(), total: 2 } });
    assert.ok(await waitFor(() => host.querySelector('[data-promo-row="p1"]')));
    pending[0].resolve({ data: { promotions: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-promo-row="p1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have products access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load promotions\.</.test(box())));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load promotions\.</.test(box()) && pending.length === 6));
});

test("admin.js mounts the promotions grid", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderPromotionsGrid("), src.indexOf("function renderPromotionCreate("));
    assert.match(render, /ShopandaPromotionsGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("products\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /discount: formatPromotionDiscountSummary,\s+confirm: confirmAdmin/);
    assert.doesNotMatch(src, /admin\/promotions\?offset=0&limit=50/);
});
