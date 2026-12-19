"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/blocks_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d };

function blocks() {
    return [
        { id: "b1", title: "Hero <top>", block_type: "hero", is_active: true, updated_at: "2026-03-01" },
        { id: "b2", title: "", block_type: "product_carousel", is_active: false, updated_at: "2026-02-01" }
    ];
}

test("queryURL and sortBy: most recently updated first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/content-blocks?offset=0&limit=20&sort=-updated_at");
    s.title = " ab&cd ";
    s.type = "rich_text";
    s.active = "false";
    s.offset = 40;
    grid.sortBy(s, "title");
    assert.equal(grid.queryURL(s), "/admin/content-blocks?offset=0&limit=20&title=ab%26cd&type=rich_text&active=false&sort=title");
    grid.sortBy(s, "title");
    assert.match(grid.queryURL(s), /sort=-title$/);
    grid.sortBy(s, "updated_at");
    assert.match(grid.queryURL(s), /sort=updated_at$/, "a new column sorts ascending");
    grid.sortBy(s, "title");
    assert.match(grid.queryURL(s), /sort=title$/, "from an ascending column too");
    s.title = " a ";
    assert.doesNotMatch(grid.queryURL(s), /title=/, "the title filter starts at two characters");
});

test("stateQuery and stateFromQuery round-trip title, type, status, sort, size and page", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("title=ab%26c&type=hero&active=true&sort=-title&size=50&page=3"));
    assert.equal(s.title, "ab&c");
    assert.equal(s.type, "hero");
    assert.equal(s.active, "true");
    assert.equal(s.sort, "title");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?title=ab%26c&type=hero&active=true&sort=-title&size=50&page=3");
    s.title = "  ";
    assert.equal(grid.stateQuery(s), "?type=hero&active=true&sort=-title&size=50&page=3");
    s.title = " q ";
    assert.match(grid.stateQuery(s), /^\?title=q&/);
    const oldest = grid.stateFromQuery(q("sort=updated_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=updated_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-updated_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=title"))), "?sort=title");
    assert.deepEqual(grid.stateFromQuery(q("type=banner&active=yes&sort=block_type&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--title")).sort, "updated_at");
    assert.equal(grid.stateFromQuery(q("active=false")).active, "false");
    assert.equal(grid.stateFromQuery(q("type=product_carousel")).type, "product_carousel");
});

test("gridHTML: title link, type, status, updated; ticks and batch bar; read-only", () => {
    const s = grid.createState();
    s.selected = ["b1"];
    s.active = "false";
    s.type = "hero";
    const html = grid.gridHTML(s, blocks(), 45, Object.assign({ canWrite: true }, view));
    assert.match(html, /<tr><td><input type="checkbox" data-block-row="b1" aria-label="Select block Hero &lt;top&gt;" checked><\/td><td><a href="\/admin\/content\/blocks\/b1" data-link>Hero &lt;top&gt;<\/a><\/td><td>Hero<\/td><td><span class="badge badge-[a-z]+">active<\/span><\/td><td>D:2026-03-01<\/td><\/tr>/);
    assert.match(html, /data-block-row="b2" aria-label="Select block b2"><\/td><td><a href="\/admin\/content\/blocks\/b2" data-link>b2<\/a><\/td><td>Product carousel<\/td><td><span class="badge badge-[a-z]+">inactive<\/span>/, "no title: the id");
    assert.match(html, /<select data-block-select="type"><option value="">All<\/option><option value="hero" selected>Hero<\/option><option value="rich_text">Rich text<\/option>/);
    assert.match(html, /<select data-block-select="active"><option value="">All<\/option><option value="true">Active<\/option><option value="false" selected>Inactive<\/option>/);
    assert.match(html, /data-block-toggle aria-label="Select all blocks on this page" data-indeterminate="1">/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-block-sort="updated_at">Updated<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /aria-sort="none"><button type="button" class="admin-sort-button" data-block-sort="title">Title<\/button>/);
    assert.match(html, /<th scope="col">Type<\/th><th scope="col">Status<\/th>/);
    assert.match(html, /Blocks 1–20 of 45/);
    assert.match(html, /data-block-count>1 selected<\/span>/);
    assert.match(html, /<button type="button" data-block-batch="activate">Activate selected<\/button>/);
    assert.match(html, /class="admin-button-danger" data-block-batch="deactivate">Deactivate selected/);
    const odd = grid.gridHTML(s, [{ id: "b/3", block_type: "x<y", is_active: true }, { id: "b4", is_active: true }], 2, Object.assign({ canWrite: true }, view));
    assert.match(odd, /href="\/admin\/content\/blocks\/b%2F3" data-link>b\/3<\/a><\/td><td>x&lt;y<\/td>/, "an unknown type shows as it is, escaped");
    assert.match(odd, /data-link>b4<\/a><\/td><td>—<\/td>/, "no type: a dash");
    assert.match(grid.gridHTML(s, [{ id: "b5", block_type: "", is_active: true }], 1, view), /data-link>b5<\/a><\/td><td>—<\/td>/, "an empty type: a dash, not All");
    s.selected = ["b1", "b2"];
    s.sort = "title";
    s.desc = false;
    s.offset = 20;
    s.title = 'x"y';
    const all = grid.gridHTML(s, blocks(), 45, Object.assign({ canWrite: true }, view));
    assert.match(all, /data-block-toggle aria-label="Select all blocks on this page" checked>/);
    assert.match(all, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-block-sort="title">Title<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(all, /data-block-filter="title" value="x&quot;y"/);
    assert.match(all, /Blocks 21–40 of 45/);
    s.selected = [];
    const none = grid.gridHTML(s, blocks(), 2, Object.assign({ canWrite: true }, view));
    assert.match(none, /data-block-batch="activate" disabled>/);
    assert.match(none, /data-block-batch="deactivate" disabled>/);
    assert.match(none, /data-block-clear disabled>/);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ canWrite: true }, view)), /data-block-toggle aria-label="Select all blocks on this page" disabled>[\s\S]*colspan="5" class="admin-muted">No content blocks found\./);
    const ro = grid.gridHTML(s, blocks(), 2, Object.assign({ canWrite: false }, view));
    assert.doesNotMatch(ro, /data-block-row|data-block-batch|data-block-toggle/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false }), /colspan="4" class="admin-muted">No content blocks found\./);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, loading: true }), /colspan="4">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, error: "x<y" }), /colspan="4" role="alert">x&lt;y</);
});

test("refusalText names blocks by title; doneText", () => {
    assert.equal(grid.refusalText({ error: { message: "2 blocks could not be changed; nothing was changed", details: { rows: [{ block_id: "b1", message: "block not found" }, { block_id: "zz", message: "invalid block id" }] } } }, { b1: "Hero" }),
        "2 blocks could not be changed; nothing was changed Hero: block not found; zz: invalid block id.");
    assert.equal(grid.refusalText(null, {}), "Blocks could not be changed. Nothing was changed.");
    assert.equal(grid.refusalText({ error: { message: "boom" } }, {}), "boom");
    assert.equal(grid.refusalText({ error: { message: "boom", details: { rows: [] } } }, {}), "boom");
    assert.equal(grid.doneText("activate", 1), "Activated 1 block.");
    assert.equal(grid.doneText("deactivate", 3), "Deactivated 3 blocks.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { changed: 2, block_ids: ["b1", "b9"] } },
        pages: { 0: blocks(), 20: [{ id: "b9", title: "Late", block_type: "rich_text", is_active: true, updated_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                if (fake.postThrows) {
                    throw new Error("net");
                }
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { blocks: fake.pages[offset] || [], total: 21 } };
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
    const box = host.querySelector('[data-block-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-block-msg]").innerHTML;
}

test("mount: ticks stay across pages; deactivate asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(answer); } });
    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b1"]')));
    tick(host, "b1");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    tick(host, "b9");
    assert.deepEqual(ui.state.selected, ["b1", "b9"]);
    assert.match(host.querySelector("[data-block-count]").innerHTML, /2 selected/);

    host.querySelector('[data-block-batch="deactivate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Deactivate 2 blocks? They disappear from every page that shows them.");
    assert.deepEqual(asked[0][1], { confirmLabel: "Deactivate", cancelLabel: "Cancel", danger: true });
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector('[data-block-batch="deactivate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.some((c) => c.method === "POST")));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/content-blocks/batch");
    assert.deepEqual(post.body, { block_ids: ["b1", "b9"], action: "deactivate" });
    assert.ok(await waitFor(() => /Deactivated 2 blocks\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: activate does not ask; a refusal keeps the selection and names the block; header toggle and clear", async () => {
    const fake = fakeAPI();
    const asked = [];
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(true); } });
    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b1"]')));
    tick(host, "b1");
    assert.equal(host.querySelector("[data-block-toggle]").indeterminate, true);
    host.querySelector('[data-block-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Activated 1 block\./.test(msg(host))));
    assert.deepEqual(asked, [], "activate does not ask");
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { block_ids: ["b1"], action: "activate" });

    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b1"]')));
    tick(host, "b1");
    fake.postResponse = { error: { message: "1 block could not be changed; nothing was changed", details: { rows: [{ block_id: "b1", message: "block not found" }] } } };
    host.querySelector('[data-block-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /block not found/.test(msg(host))), msg(host));
    assert.match(msg(host), /Hero &lt;top&gt;: block not found/);
    assert.deepEqual(ui.state.selected, ["b1"]);

    host.querySelector("[data-block-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    const head = host.querySelector("[data-block-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["b1", "b2"]);
    const again = host.querySelector("[data-block-toggle]");
    again.checked = false;
    again.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, []);

    tick(host, "b2");
    let release;
    fake.postResponse = new Promise((r) => { release = r; });
    host.querySelector('[data-block-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.filter((c) => c.method === "POST").length === 3));
    assert.equal(msg(host), "", "the old message goes while the change runs");
    release({ data: { changed: 1, block_ids: ["b2"] } });
    assert.ok(await waitFor(() => /Activated 1 block\./.test(msg(host))));

    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b2"]')));
    tick(host, "b2");
    fake.postThrows = true;
    host.querySelector('[data-block-batch="activate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Blocks could not be changed\. Nothing was changed\./.test(msg(host))));
});

test("mount: filter, selects, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b9"]')));
    fake.calls.length = 0;
    const active = host.querySelector('[data-block-select="active"]');
    active.value = "true";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/content-blocks?offset=0&limit=20&active=true&sort=-updated_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const type = host.querySelector('[data-block-select="type"]');
    type.value = "hero";
    type.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2].url, "/admin/content-blocks?offset=0&limit=20&type=hero&active=true&sort=-updated_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    const title = host.querySelector('[data-block-filter="title"]');
    title.value = "ab";
    title.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.equal(fake.calls[4].url, "/admin/content-blocks?offset=0&limit=20&title=ab&type=hero&active=true&sort=-updated_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-block-filter="title"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-block-sort="title"]'));
    host.querySelector('[data-block-sort="title"]').dispatchEvent({ type: "click" });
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

test("mount: without a confirm, deactivate runs at once", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b1"]')));
    tick(host, "b1");
    host.querySelector('[data-block-batch="deactivate"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Deactivated 1 block\./.test(msg(host))));
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { block_ids: ["b1"], action: "deactivate" });
});

test("mount: read-only shows no ticks or batch bar", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake, { canWrite: false });
    assert.ok(await waitFor(() => host.querySelector("[data-link]")));
    assert.equal(host.querySelector("[data-block-row]"), null);
    assert.equal(host.querySelector("[data-block-batch]"), null);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector('[data-block-filter="title"]');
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
    const { host } = mountGrid(fake, { query: new URLSearchParams("type=hero&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/content-blocks\?offset=160&limit=20&type=hero&/);
    assert.match(fake.calls[1].url, /^\/admin\/content-blocks\?offset=20&limit=20&type=hero&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?type=hero&page=2"]);
    await waitFor(() => host.querySelector('[data-block-select="active"]'));
    const active = host.querySelector('[data-block-select="active"]');
    active.value = "false";
    active.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?type=hero&active=false");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), canWrite: true, formatDate: view.formatDate });
    const box = () => host.querySelector("[data-block-grid]").innerHTML;
    assert.match(box(), /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { blocks: blocks(), total: 2 } });
    assert.ok(await waitFor(() => host.querySelector('[data-block-row="b1"]')));
    pending[0].resolve({ data: { blocks: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-block-row="b1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have content blocks access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load content blocks\.</.test(box())));
    ui.reload();
    pending[5].resolve({ data: [] });
    assert.ok(await waitFor(() => /role="alert">Failed to load content blocks\.</.test(box()) && pending.length === 6));
});

test("admin.js mounts the blocks grid; the placements panel reads data.blocks", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderBlocksGrid("), src.indexOf("function renderBlockCreate("));
    assert.match(render, /ShopandaContentBlocksGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("content\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatDate: formatDate,\s+confirm: confirmAdmin/);
    assert.match(render, /id=\\"new-block-btn\\">New Block<\/a>/);
    assert.match(render, /id=\\"home-block-placements-btn\\">Home page blocks<\/a>/);
    assert.doesNotMatch(src, /admin\/content-blocks\?offset=0&limit=50/);
    assert.match(src, /api\("\/admin\/content-blocks\?offset=0&limit=100&sort=title"\)/);
    assert.match(src, /normalizeContentBlocks\(blocksBody && blocksBody\.data && blocksBody\.data\.blocks\)/);
});
