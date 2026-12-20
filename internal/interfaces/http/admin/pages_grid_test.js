"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/pages_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d };

function pages() {
    return [
        { id: "p1", title: "About <us>", slug: "about-us", language: "en", is_active: true, updated_at: "2026-03-01" },
        { id: "p2", title: "", slug: "draft&page", language: "", is_active: false, updated_at: "2026-02-01" }
    ];
}

test("queryURL and sortBy: most recently updated first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/pages?offset=0&limit=20&sort=-updated_at");
    s.title = " ab&cd ";
    s.slug = " a/b ";
    s.active = "false";
    s.offset = 40;
    grid.sortBy(s, "title");
    assert.equal(grid.queryURL(s), "/admin/pages?offset=0&limit=20&title=ab%26cd&slug=a%2Fb&active=false&sort=title");
    grid.sortBy(s, "title");
    assert.match(grid.queryURL(s), /sort=-title$/);
    grid.sortBy(s, "updated_at");
    assert.match(grid.queryURL(s), /sort=updated_at$/, "a new column sorts ascending");
    grid.sortBy(s, "title");
    assert.match(grid.queryURL(s), /sort=title$/, "from an ascending column too");
    s.title = "a";
    s.slug = " b ";
    assert.doesNotMatch(grid.queryURL(s), /title=|slug=/, "the text filters start at two characters");
});

test("stateQuery and stateFromQuery round-trip title, slug, status, sort, size and page", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("title=ab%26c&slug=x-y&active=true&sort=-title&size=50&page=3"));
    assert.equal(s.title, "ab&c");
    assert.equal(s.slug, "x-y");
    assert.equal(s.active, "true");
    assert.equal(s.sort, "title");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?title=ab%26c&slug=x-y&active=true&sort=-title&size=50&page=3");
    s.title = "  ";
    s.slug = " q ";
    assert.equal(grid.stateQuery(s), "?slug=q&active=true&sort=-title&size=50&page=3");
    const oldest = grid.stateFromQuery(q("sort=updated_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=updated_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-updated_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=title"))), "?sort=title");
    assert.deepEqual(grid.stateFromQuery(q("active=yes&sort=slug&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--title")).sort, "updated_at");
    assert.equal(grid.stateFromQuery(q("active=false")).active, "false");
});

test("gridHTML: title link, slug, language, status, updated; ticks and batch bar; read-only", () => {
    const s = grid.createState();
    s.selected = ["p1"];
    s.active = "false";
    const html = grid.gridHTML(s, pages(), 45, Object.assign({ canWrite: true }, view));
    assert.match(html, /<tr><td><input type="checkbox" data-page-row="p1" aria-label="Select page About &lt;us&gt;" checked><\/td><td><a href="\/admin\/content\/pages\/p1" data-link>About &lt;us&gt;<\/a><\/td><td>about-us<\/td><td>en<\/td><td><span class="badge badge-[a-z]+">active<\/span><\/td><td>D:2026-03-01<\/td><\/tr>/);
    assert.match(html, /data-page-row="p2" aria-label="Select page draft&amp;page"><\/td><td><a href="\/admin\/content\/pages\/p2" data-link>draft&amp;page<\/a><\/td><td>draft&amp;page<\/td><td>—<\/td><td><span class="badge badge-[a-z]+">draft<\/span>/, "no title: the slug; no language: a dash");
    assert.match(html, /<option value="false" selected>Draft<\/option>/);
    assert.match(html, /data-page-toggle aria-label="Select all pages on this page" data-indeterminate="1">/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-page-sort="updated_at">Updated<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /aria-sort="none"><button type="button" class="admin-sort-button" data-page-sort="title">Title<\/button>/);
    assert.match(html, /Pages 1–20 of 45/);
    assert.match(html, /data-page-count>1 selected<\/span>/);
    assert.match(html, /<button type="button" data-page-batch="publish">Publish selected<\/button>/);
    assert.match(html, /class="admin-button-danger" data-page-batch="unpublish">Unpublish selected/);
    assert.match(grid.gridHTML(s, [{ id: "p/3", is_active: false }], 1, Object.assign({ canWrite: true }, view)), /href="\/admin\/content\/pages\/p%2F3" data-link>p\/3<\/a>/);
    s.selected = ["p1", "p2"];
    s.sort = "title";
    s.desc = false;
    s.offset = 20;
    s.title = 'x"y';
    const all = grid.gridHTML(s, pages(), 45, Object.assign({ canWrite: true }, view));
    assert.match(all, /data-page-toggle aria-label="Select all pages on this page" checked>/);
    assert.match(all, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-page-sort="title">Title<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(all, /data-page-filter="title" value="x&quot;y"/);
    assert.match(all, /Pages 21–40 of 45/);
    s.selected = [];
    const none = grid.gridHTML(s, pages(), 2, Object.assign({ canWrite: true }, view));
    assert.match(none, /data-page-batch="publish" disabled>/);
    assert.match(none, /data-page-batch="unpublish" disabled>/);
    assert.match(none, /data-page-clear disabled>/);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ canWrite: true }, view)), /data-page-toggle aria-label="Select all pages on this page" disabled>[\s\S]*colspan="6" class="admin-muted">No pages found\./);
    const ro = grid.gridHTML(s, pages(), 2, Object.assign({ canWrite: false }, view));
    assert.doesNotMatch(ro, /data-page-row|data-page-batch|data-page-toggle/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false }), /colspan="5" class="admin-muted">No pages found\./);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, loading: true }), /colspan="5">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, error: "x<y" }), /colspan="5" role="alert">x&lt;y</);
});

test("refusalText names pages by title; doneText", () => {
    assert.equal(grid.refusalText({ error: { message: "2 pages could not be changed; nothing was changed", details: { rows: [{ page_id: "p1", message: "page not found" }, { page_id: "zz", message: "invalid page id" }] } } }, { p1: "About" }),
        "2 pages could not be changed; nothing was changed About: page not found; zz: invalid page id.");
    assert.equal(grid.refusalText(null, {}), "Pages could not be changed. Nothing was changed.");
    assert.equal(grid.refusalText({ error: { message: "boom" } }, {}), "boom");
    assert.equal(grid.refusalText({ error: { message: "boom", details: { rows: [] } } }, {}), "boom");
    assert.equal(grid.doneText("publish", 1), "Published 1 page.");
    assert.equal(grid.doneText("unpublish", 3), "Unpublished 3 pages.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { changed: 2, page_ids: ["p1", "p9"] } },
        pages: { 0: pages(), 20: [{ id: "p9", title: "Late", slug: "late", is_active: true, updated_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                if (fake.postThrows) {
                    throw new Error("net");
                }
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { pages: fake.pages[offset] || [], total: 21 } };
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
    const box = host.querySelector('[data-page-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-page-msg]").innerHTML;
}

test("mount: ticks stay across pages; unpublish asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(answer); } });
    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p1"]')));
    tick(host, "p1");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    tick(host, "p9");
    assert.deepEqual(ui.state.selected, ["p1", "p9"]);
    assert.match(host.querySelector("[data-page-count]").innerHTML, /2 selected/);

    host.querySelector('[data-page-batch="unpublish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Unpublish 2 pages? They go offline at once and their links stop working.");
    assert.deepEqual(asked[0][1], { confirmLabel: "Unpublish", cancelLabel: "Cancel", danger: true });
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector('[data-page-batch="unpublish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.some((c) => c.method === "POST")));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/pages/batch");
    assert.deepEqual(post.body, { page_ids: ["p1", "p9"], action: "unpublish" });
    assert.ok(await waitFor(() => /Unpublished 2 pages\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: publish does not ask; a refusal keeps the selection and names the page; header toggle and clear", async () => {
    const fake = fakeAPI();
    const asked = [];
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(true); } });
    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p1"]')));
    tick(host, "p1");
    assert.equal(host.querySelector("[data-page-toggle]").indeterminate, true);
    host.querySelector('[data-page-batch="publish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Published 1 page\./.test(msg(host))));
    assert.deepEqual(asked, [], "publish does not ask");
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { page_ids: ["p1"], action: "publish" });

    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p2"]')));
    tick(host, "p2");
    fake.postResponse = { error: { message: "1 page could not be changed; nothing was changed", details: { rows: [{ page_id: "p2", message: "page not found" }] } } };
    host.querySelector('[data-page-batch="publish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /page not found/.test(msg(host))), msg(host));
    assert.match(msg(host), /draft&amp;page: page not found/, "no title: named by slug");
    assert.deepEqual(ui.state.selected, ["p2"]);

    host.querySelector("[data-page-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    const head = host.querySelector("[data-page-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["p1", "p2"]);
    const again = host.querySelector("[data-page-toggle]");
    again.checked = false;
    again.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, []);

    tick(host, "p2");
    let release;
    fake.postResponse = new Promise((r) => { release = r; });
    host.querySelector('[data-page-batch="publish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.filter((c) => c.method === "POST").length === 3));
    assert.equal(msg(host), "", "the old message goes while the change runs");
    release({ data: { changed: 1, page_ids: ["p2"] } });
    assert.ok(await waitFor(() => /Published 1 page\./.test(msg(host))));

    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p2"]')));
    tick(host, "p2");
    fake.postThrows = true;
    host.querySelector('[data-page-batch="publish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Pages could not be changed\. Nothing was changed\./.test(msg(host))));
});

test("mount: filters, select, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p9"]')));
    fake.calls.length = 0;
    const active = host.querySelector('[data-page-select="active"]');
    active.value = "true";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/pages?offset=0&limit=20&active=true&sort=-updated_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const title = host.querySelector('[data-page-filter="title"]');
    title.value = "ab";
    title.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2].url, "/admin/pages?offset=0&limit=20&title=ab&active=true&sort=-updated_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-page-filter="title"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    const slug = host.querySelector('[data-page-filter="slug"]');
    slug.value = "cd";
    slug.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.equal(fake.calls[4].url, "/admin/pages?offset=0&limit=20&title=ab&slug=cd&active=true&sort=-updated_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-page-filter="slug"]')), "focus returns to the slug filter");
    await waitFor(() => host.querySelector('[data-page-sort="title"]'));
    host.querySelector('[data-page-sort="title"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 6));
    assert.match(fake.calls[5].url, /offset=0&.*sort=title$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 7));
    assert.match(fake.calls[6].url, /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: without a confirm, unpublish runs at once", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p1"]')));
    tick(host, "p1");
    host.querySelector('[data-page-batch="unpublish"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Unpublished 1 page\./.test(msg(host))));
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { page_ids: ["p1"], action: "unpublish" });
});

test("mount: read-only shows no ticks or batch bar", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake, { canWrite: false });
    assert.ok(await waitFor(() => host.querySelector("[data-link]")));
    assert.equal(host.querySelector("[data-page-row]"), null);
    assert.equal(host.querySelector("[data-page-batch]"), null);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector('[data-page-filter="title"]');
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "ab";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /&title=ab&/);
});

test("mount: reads the view from the query and reports it after each load; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("slug=ab&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/pages\?offset=160&limit=20&slug=ab&/);
    assert.match(fake.calls[1].url, /^\/admin\/pages\?offset=20&limit=20&slug=ab&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?slug=ab&page=2"]);
    await waitFor(() => host.querySelector('[data-page-select="active"]'));
    const active = host.querySelector('[data-page-select="active"]');
    active.value = "false";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?slug=ab&active=false");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), canWrite: true, formatDate: view.formatDate });
    const box = () => host.querySelector("[data-page-grid]").innerHTML;
    assert.match(box(), /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { pages: pages(), total: 2 } });
    assert.ok(await waitFor(() => host.querySelector('[data-page-row="p1"]')));
    pending[0].resolve({ data: { pages: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-page-row="p1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have pages access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load pages\.</.test(box())));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load pages\.</.test(box()) && pending.length === 6));
});

test("admin.js mounts the pages grid", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderPagesGrid("), src.indexOf("function renderPageCreate("));
    assert.match(render, /ShopandaPagesGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("content\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatDate: formatDate,\s+confirm: confirmAdmin/);
    assert.match(render, /New Page<\/a>/);
    assert.doesNotMatch(src, /admin\/pages\?offset=0&limit=50/);
});
