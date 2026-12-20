"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/media_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const view = { formatDate: (d) => "D:" + d, formatBytes: (n) => n + "B" };

function assets() {
    return [
        { id: "m1", filename: "hero <1>.png", mime_type: "image/png", size: 2048, url: "/media/hero.png", thumbnails: { small: "/media/hero_sm.png" }, created_at: "2026-03-01" },
        { id: "m2", filename: "", mime_type: "application/pdf", size: 10, url: "/media/guide.pdf", thumbnails: {}, created_at: "2026-02-01" }
    ];
}

test("queryURL and sortBy: newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/media?offset=0&limit=20&sort=-created_at");
    s.q = " ab&cd ";
    s.type = "pdf";
    s.offset = 40;
    grid.sortBy(s, "size");
    assert.equal(grid.queryURL(s), "/admin/media?offset=0&limit=20&q=ab%26cd&type=pdf&sort=size");
    grid.sortBy(s, "size");
    assert.match(grid.queryURL(s), /sort=-size$/);
    grid.sortBy(s, "filename");
    assert.match(grid.queryURL(s), /sort=filename$/, "a new column sorts ascending");
    grid.sortBy(s, "created_at");
    assert.match(grid.queryURL(s), /sort=created_at$/);
    s.q = " a ";
    assert.doesNotMatch(grid.queryURL(s), /q=/, "the name filter starts at two characters");
});

test("stateQuery and stateFromQuery round-trip name, type, sort, size and page", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("q=ab%26c&type=image&sort=-size&size=50&page=3"));
    assert.equal(s.q, "ab&c");
    assert.equal(s.type, "image");
    assert.equal(s.sort, "size");
    assert.equal(s.desc, true);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?q=ab%26c&type=image&sort=-size&size=50&page=3");
    s.q = "  ";
    assert.equal(grid.stateQuery(s), "?type=image&sort=-size&size=50&page=3");
    s.q = " x ";
    assert.match(grid.stateQuery(s), /^\?q=x&/);
    const oldest = grid.stateFromQuery(q("sort=created_at"));
    assert.equal(oldest.desc, false);
    assert.equal(grid.stateQuery(oldest), "?sort=created_at", "oldest first is not the default view");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-created_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=filename"))), "?sort=filename");
    assert.deepEqual(grid.stateFromQuery(q("type=video&sort=mime_type&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("sort=--size")).sort, "created_at");
    assert.equal(grid.stateFromQuery(q("type=zip")).type, "zip");
});

test("typeLabel", () => {
    assert.equal(grid.typeLabel("application/pdf"), "PDF");
    assert.equal(grid.typeLabel("application/zip"), "ZIP");
    assert.equal(grid.typeLabel("image/x-icon"), "Icon");
    assert.equal(grid.typeLabel("image/svg+xml"), "SVG");
    assert.equal(grid.typeLabel("image/webp"), "WEBP");
    assert.equal(grid.typeLabel("text/plain"), "text/plain");
    assert.equal(grid.typeLabel(""), "—");
    assert.equal(grid.typeLabel(undefined), "—");
});

test("gridHTML: preview, name, type, size, uploaded, actions; ticks and batch bar; read-only", () => {
    const s = grid.createState();
    s.selected = ["m1"];
    s.type = "image";
    const html = grid.gridHTML(s, assets(), 45, Object.assign({ canWrite: true }, view));
    assert.match(html, /<tr><td><input type="checkbox" data-media-row="m1" aria-label="Select file hero &lt;1&gt;.png" checked><\/td><td><img src="\/media\/hero_sm.png" alt="" loading="lazy" width="48" height="48" style="object-fit:cover"><\/td><td>hero &lt;1&gt;.png<\/td><td>PNG<\/td><td>2048B<\/td><td>D:2026-03-01<\/td><td><button type="button" class="secondary" data-media-preview="m1">Preview<\/button> <button type="button" class="secondary" data-media-copy="m1">Copy URL<\/button><\/td><\/tr>/);
    assert.match(html, /data-media-row="m2" aria-label="Select file m2"><\/td><td><span class="admin-muted">—<\/span><\/td><td>m2<\/td><td>PDF<\/td><td>10B<\/td>/, "a PDF has no preview; no name: the id");
    assert.match(html, /<select data-media-select="type"><option value="">All<\/option><option value="image" selected>Images<\/option><option value="pdf">PDF<\/option><option value="zip">ZIP<\/option>/);
    assert.match(html, /data-media-toggle aria-label="Select all files on this page" data-indeterminate="1">/);
    assert.match(html, /<th scope="col">Preview<\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-media-sort="filename">Name<\/button><\/th><th scope="col">Type<\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-media-sort="size">Size<\/button><\/th><th scope="col" aria-sort="descending"><button type="button" class="admin-sort-button" data-media-sort="created_at">Uploaded<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th><th scope="col">Actions<\/th>/);
    assert.match(html, /Files 1–20 of 45/);
    assert.match(html, /data-media-count>1 selected<\/span>/);
    assert.match(html, /<button type="button" class="admin-button-danger" data-media-delete>Delete selected<\/button>/);
    const odd = grid.gridHTML(s, [
        { id: 'x"1', filename: "a.png", mime_type: "image/png", url: "/media/a.png" },
        { id: "x2", filename: "b.png", mime_type: "image/png", thumbnails: { medium: "/m.png" } },
        { id: "x5", filename: "e.png", mime_type: "image/png", thumbnails: { small: "/s5.png", medium: "/m5.png" } },
        { id: "x3", filename: "c.png", mime_type: "image/png" },
        { id: "x4", filename: "d.png", mime_type: "image/png", url: 'a"b' }
    ], 4, Object.assign({ canWrite: true }, view));
    assert.match(odd, /data-media-row="x&quot;1"[\s\S]*<img src="\/media\/a.png"/, "no thumbnail: the file itself");
    assert.match(odd, /<img src="\/m.png"/, "the medium thumbnail");
    assert.match(odd, /<img src="\/s5.png"/, "the small thumbnail first");
    assert.match(odd, /aria-label="Select file c.png"><\/td><td><span class="admin-muted">—<\/span>/, "no URL: no preview");
    assert.match(odd, /<img src="a&quot;b"/);
    assert.match(odd, /data-media-preview="x&quot;1"/);
    s.selected = ["m1", "m2"];
    s.sort = "filename";
    s.desc = false;
    s.offset = 20;
    s.q = 'x"y';
    const all = grid.gridHTML(s, assets(), 45, Object.assign({ canWrite: true }, view));
    assert.match(all, /data-media-toggle aria-label="Select all files on this page" checked>/);
    assert.match(all, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-media-sort="filename">Name<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(all, /data-media-filter="q" value="x&quot;y"/);
    assert.match(all, /Files 21–40 of 45/);
    s.selected = [];
    const none = grid.gridHTML(s, assets(), 2, Object.assign({ canWrite: true }, view));
    assert.match(none, /data-media-delete disabled>/);
    assert.match(none, /data-media-clear disabled>/);
    assert.match(grid.gridHTML(s, [], 0, Object.assign({ canWrite: true }, view)), /data-media-toggle aria-label="Select all files on this page" disabled>[\s\S]*colspan="7" class="admin-muted">No files found\./);
    const ro = grid.gridHTML(s, assets(), 2, Object.assign({ canWrite: false }, view));
    assert.doesNotMatch(ro, /data-media-row|data-media-delete|data-media-toggle/);
    assert.match(ro, /data-media-preview="m1"/, "read-only keeps Preview and Copy URL");
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false }), /colspan="6" class="admin-muted">No files found\./);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, loading: true }), /colspan="6">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false, error: "x<y" }), /colspan="6" role="alert">x&lt;y</);
});

test("refusalText names files; doneText", () => {
    assert.equal(grid.refusalText({ error: { message: "2 files could not be deleted; nothing was deleted", details: { rows: [{ asset_id: "m1", message: "media file is in use: store logo (Main); choose another file there first" }, { asset_id: "zz", message: "file not found" }] } } }, { m1: "logo.png" }),
        "2 files could not be deleted; nothing was deleted logo.png: media file is in use: store logo (Main); choose another file there first; zz: file not found.");
    assert.equal(grid.refusalText(null, {}), "Files could not be deleted.");
    assert.equal(grid.refusalText({ error: { message: "boom" } }, {}), "boom");
    assert.equal(grid.refusalText({ error: { message: "boom", details: { rows: [] } } }, {}), "boom");
    assert.equal(grid.doneText(1), "Deleted 1 file.");
    assert.equal(grid.doneText(3), "Deleted 3 files.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { deleted: 2, asset_ids: ["m1", "m9"] } },
        pages: { 0: assets(), 20: [{ id: "m9", filename: "late.png", mime_type: "image/png", size: 1, url: "/media/late.png", created_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                if (fake.postThrows) {
                    throw new Error("net");
                }
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { assets: fake.pages[offset] || [], total: 21 } };
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount(Object.assign({ host, api: fake.api, canWrite: true, formatDate: view.formatDate, formatBytes: view.formatBytes, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, ui };
}

function tick(host, id) {
    const box = host.querySelector('[data-media-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-media-msg]").innerHTML;
}

function posts(fake) {
    return fake.calls.filter((c) => c.method === "POST");
}

test("mount: ticks stay across pages; delete asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, { confirm: (m, o) => { asked.push([m, o]); return Promise.resolve(answer); } });
    assert.ok(await waitFor(() => host.querySelector('[data-media-row="m1"]')));
    tick(host, "m1");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-media-row="m9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    tick(host, "m9");
    assert.deepEqual(ui.state.selected, ["m1", "m9"]);
    assert.match(host.querySelector("[data-media-count]").innerHTML, /2 selected/);

    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Delete 2 files? This cannot be undone. Files that are in use are not deleted.");
    assert.deepEqual(asked[0][1], { confirmLabel: "Delete", cancelLabel: "Cancel", danger: true });
    await new Promise((r) => setImmediate(r));
    assert.equal(posts(fake).length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 1));
    assert.equal(posts(fake)[0].url, "/admin/media/batch");
    assert.deepEqual(posts(fake)[0].body, { asset_ids: ["m1", "m9"], action: "delete" });
    assert.ok(await waitFor(() => /Deleted 2 files\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: a refusal keeps the selection and names the file; an incomplete delete drops what went and reloads", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake, { confirm: () => Promise.resolve(true) });
    assert.ok(await waitFor(() => host.querySelector('[data-media-row="m1"]')));
    tick(host, "m1");
    tick(host, "m2");
    assert.ok(!host.querySelector("[data-media-toggle]").indeterminate, "all ticked: not indeterminate");
    fake.postResponse = { error: { message: "1 file could not be deleted; nothing was deleted", details: { rows: [{ asset_id: "m1", message: "media file is in use: hero block (Spring); choose another file there first" }] } } };
    const gets = () => fake.calls.filter((c) => c.method === "GET").length;
    const before = gets();
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /in use/.test(msg(host))), msg(host));
    assert.match(msg(host), /hero &lt;1&gt;\.png: media file is in use: hero block \(Spring\)/);
    assert.deepEqual(ui.state.selected, ["m1", "m2"]);
    await new Promise((r) => setImmediate(r));
    assert.equal(gets(), before, "a refusal does not reload");

    fake.postResponse = { error: { message: "1 of 2 files deleted; the others could not be deleted", details: { deleted_asset_ids: ["m2"], rows: [{ asset_id: "m1", message: "could not be deleted" }] } } };
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /1 of 2 files deleted/.test(msg(host)) && gets() === before + 1));
    assert.match(msg(host), /hero &lt;1&gt;\.png: could not be deleted\./);
    assert.deepEqual(ui.state.selected, ["m1"], "the deleted file leaves the selection");

    fake.postResponse = { error: { message: "x", details: { deleted_asset_ids: [] } } };
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 3));
    await new Promise((r) => setImmediate(r));
    assert.equal(gets(), before + 1, "nothing deleted: no reload");

    let release;
    fake.postResponse = new Promise((r) => { release = r; });
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => posts(fake).length === 4));
    assert.equal(msg(host), "", "the old message goes while the delete runs");
    release({ data: { deleted: 1, asset_ids: ["m1"] } });
    assert.ok(await waitFor(() => /Deleted 1 file\./.test(msg(host))));

    tick(host, "m2");
    assert.deepEqual(ui.state.selected, ["m2"]);
    host.querySelector("[data-media-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    assert.equal(host.querySelector('[data-media-row="m2"]').checked, false, "Clear unticks the rows");
    const head = host.querySelector("[data-media-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["m1", "m2"]);
    const again = host.querySelector("[data-media-toggle]");
    again.checked = false;
    again.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, []);
    tick(host, "m1");
    assert.equal(host.querySelector("[data-media-toggle]").indeterminate, true);

    fake.postThrows = true;
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /role="alert"|Files could not be deleted\./.test(msg(host)) && /Files could not be deleted\./.test(msg(host))));
});

test("mount: Preview and Copy URL pass the row's file", async () => {
    const fake = fakeAPI();
    const previewed = [];
    const copied = [];
    const { host } = mountGrid(fake, { canWrite: false, preview: (a) => previewed.push(a.id), copy: (a) => copied.push(a.url) });
    assert.ok(await waitFor(() => host.querySelector('[data-media-preview="m2"]')));
    host.querySelector('[data-media-preview="m2"]').dispatchEvent({ type: "click" });
    host.querySelector('[data-media-copy="m1"]').dispatchEvent({ type: "click" });
    assert.deepEqual(previewed, ["m2"]);
    assert.deepEqual(copied, ["/media/hero.png"]);
    assert.match(msg(host), /Copied URL for hero &lt;1&gt;\.png\./);
    host.querySelector('[data-media-copy="m2"]').dispatchEvent({ type: "click" });
    assert.match(msg(host), /Copied URL for m2\./);
    assert.equal(host.querySelector("[data-media-row]"), null, "read-only: no ticks");
    assert.equal(host.querySelector("[data-media-delete]"), null);

    const quiet = mountGrid(fakeAPI(), {});
    assert.ok(await waitFor(() => quiet.host.querySelector('[data-media-copy="m1"]')));
    quiet.host.querySelector('[data-media-preview="m1"]').dispatchEvent({ type: "click" });
    quiet.host.querySelector('[data-media-copy="m1"]').dispatchEvent({ type: "click" });
    assert.equal(msg(quiet.host), "", "without copy, no message");
});

test("mount: filter, type, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-media-row="m9"]')));
    fake.calls.length = 0;
    const type = host.querySelector('[data-media-select="type"]');
    type.value = "zip";
    type.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/media?offset=0&limit=20&type=zip&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    const name = host.querySelector('[data-media-filter="q"]');
    name.value = "ab";
    name.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.equal(fake.calls[2].url, "/admin/media?offset=0&limit=20&q=ab&type=zip&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-media-filter="q"]')), "focus returns to the filter");
    await waitFor(() => host.querySelector('[data-media-sort="size"]'));
    host.querySelector('[data-media-sort="size"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.match(fake.calls[3].url, /offset=0&.*sort=size$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4].url, /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: without a confirm, delete runs at once", async () => {
    const fake = fakeAPI();
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-media-row="m1"]')));
    tick(host, "m1");
    host.querySelector("[data-media-delete]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Deleted 1 file\./.test(msg(host))));
    assert.deepEqual(posts(fake)[0].body, { asset_ids: ["m1"], action: "delete" });
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => fake.calls.length === 1 && host.querySelector("[data-media-preview]")));
    const input = host.querySelector('[data-media-filter="q"]');
    input.value = "a";
    input.dispatchEvent({ type: "input" });
    input.value = "ab";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /&q=ab&/);
});

test("mount: reads the view from the query and reports it after each load; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { host } = mountGrid(fake, { query: new URLSearchParams("type=image&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/media\?offset=160&limit=20&type=image&/);
    assert.match(fake.calls[1].url, /^\/admin\/media\?offset=20&limit=20&type=image&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?type=image&page=2"]);
    await waitFor(() => host.querySelector('[data-media-select="type"]'));
    const type = host.querySelector('[data-media-select="type"]');
    type.value = "pdf";
    type.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?type=pdf");
});

test("mount: errors; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve, reject) => pending.push({ resolve, reject })), canWrite: true, formatDate: view.formatDate, formatBytes: view.formatBytes });
    const box = () => host.querySelector("[data-media-grid]").innerHTML;
    assert.match(box(), /Loading…/);
    ui.reload();
    pending[1].resolve({ data: { assets: assets(), total: 2 } });
    assert.ok(await waitFor(() => host.querySelector('[data-media-row="m1"]')));
    pending[0].resolve({ data: { assets: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-media-row="m1"]'), "the older answer does not replace the page");
    ui.reload();
    pending[2].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have media access\./.test(box())));
    ui.reload();
    pending[3].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(box())));
    ui.reload();
    pending[4].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load media library\.</.test(box())));
    ui.reload();
    pending[5].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load media library\.</.test(box()) && pending.length === 6));
});

test("admin.js mounts the media grid; uploads reload it", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderMediaLibrary("), src.indexOf("function renderSettingsPage("));
    assert.match(render, /ShopandaMediaGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("media\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /formatDate: formatDate,\s+formatBytes: formatBytes,/);
    assert.match(render, /openAssetPreview\(normalizeAssets\(\[asset\]\)\[0\], null\)/);
    assert.match(render, /copyText\(asset\.url\)/);
    assert.match(render, /confirm: confirmAdmin/);
    assert.match(render, /reload: library\.reload/);
    assert.match(render, /id="media-upload-input"/);
    const manager = src.slice(src.indexOf("function setupMediaManager("), src.indexOf("function renderMediaAssets("));
    assert.match(manager, /options\.reload\(\);/);
    assert.doesNotMatch(manager, /\/admin\/media\?offset=0&limit=100/);
});

test("admin.js media page accepts SVG and says so", () => {
    const src = require("fs").readFileSync(require("path").join(__dirname, "dist/admin.js"), "utf8");
    assert.match(src, /<input type="file" id="media-upload-input" accept="image\/\*,\.ico,image\/x-icon,\.svg,image\/svg\+xml,\.pdf,application\/pdf" multiple>/);
    assert.match(src, /<div id="media-dropzone" class="media-dropzone">Drop images, PDF documents, an \.svg logo or an \.ico favicon here, or use the file picker\.<\/div>/);
});
