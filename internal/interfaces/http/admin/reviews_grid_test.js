"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/reviews_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

function reviews() {
    return [
        { id: "r1", product_id: "p1", product_name: "Blue Mug", customer_id: "c1", author_name: "Ada Lovelace", author_email: "ada@example.com", rating: 5, title: "Great", body: "Lovely <b>mug</b>", status: "pending", created_at: "2026-03-01T10:00:00Z" },
        { id: "r2", product_id: "p1", product_name: "Blue Mug", customer_id: "c2", author_name: "Bob", rating: 2, title: "", body: "Meh", status: "approved", created_at: "2026-02-01T10:00:00Z" },
        { id: "r3", product_id: "p2", product_name: "Tee", customer_id: "c1", author_name: "", rating: 1, title: "Bad", body: "", status: "rejected", created_at: "2026-01-01T10:00:00Z" }
    ];
}

test("queryURL and sortBy: pending, newest first by default; a second click reverses", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/reviews?offset=0&limit=20&status=pending&sort=-created_at");
    s.product = " mug ";
    s.author = "a&b";
    s.status = "";
    s.rating = "4";
    s.offset = 40;
    grid.sortBy(s, "rating");
    assert.equal(grid.queryURL(s), "/admin/reviews?offset=0&limit=20&product=mug&author=a%26b&rating=4&sort=rating");
    grid.sortBy(s, "rating");
    assert.match(grid.queryURL(s), /sort=-rating$/);
    grid.sortBy(s, "created_at");
    assert.match(grid.queryURL(s), /sort=created_at$/, "a new column sorts ascending");
    const u = grid.createState();
    grid.sortBy(u, "rating");
    grid.sortBy(u, "created_at");
    assert.match(grid.queryURL(u), /sort=created_at$/, "moving to another column sorts it ascending");
    assert.equal(grid.queryURL(grid.createState("p 1")), "/admin/reviews?offset=0&limit=20&product_id=p%201&status=pending&sort=-created_at");
});

test("textFilter: text filters start at two characters", () => {
    const s = grid.createState();
    s.product = " m ";
    s.author = "ad";
    assert.equal(grid.queryURL(s), "/admin/reviews?offset=0&limit=20&author=ad&status=pending&sort=-created_at");
});

test("stateQuery and stateFromQuery: the default view is no query; others round-trip; bad values keep defaults", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("product=p1&product_name=Blue%20mug&author=ada&status=all&rating=4&sort=rating&size=50&page=3"));
    assert.equal(s.productID, "p1");
    assert.equal(s.product, "Blue mug");
    assert.equal(s.author, "ada");
    assert.equal(s.status, "");
    assert.equal(s.rating, "4");
    assert.equal(s.sort, "rating");
    assert.equal(s.desc, false);
    assert.equal(s.limit, 50);
    assert.equal(s.offset, 100);
    assert.equal(grid.stateQuery(s), "?product=p1&product_name=Blue%20mug&author=ada&status=all&rating=4&sort=rating&size=50&page=3");
    assert.equal(grid.queryURL(s), "/admin/reviews?offset=100&limit=50&product_id=p1&product=Blue%20mug&author=ada&rating=4&sort=rating");
    const r = grid.stateFromQuery(q("status=rejected&sort=-rating"));
    assert.equal(r.status, "rejected");
    assert.equal(r.desc, true);
    assert.equal(grid.stateQuery(r), "?status=rejected&sort=-rating");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=created_at"))), "?sort=created_at");
    const bad = grid.stateFromQuery(q("status=gone&rating=6&sort=title&size=7&page=1.5"));
    assert.deepEqual(bad, grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("rating=45")).rating, "");
    assert.equal(grid.stateFromQuery(q("sort=--rating")).sort, "created_at");
});

test("gridHTML: only pending rows tick; product, author, email; per-row actions; read-only", () => {
    const s = grid.createState();
    s.selected = ["r1"];
    const html = grid.gridHTML(s, reviews(), 45, { canWrite: true });
    assert.match(html, /data-rev-row="r1" aria-label="Select review Great" checked>/);
    assert.match(html, /data-rev-row="r2" aria-label="Select review r2" disabled>/);
    assert.match(html, /data-rev-row="r3" aria-label="Select review Bad" disabled>/);
    assert.match(html, /<a href="\/admin\/products\/p1" data-link>Blue Mug<\/a>/);
    assert.match(html, /Ada Lovelace<div class="admin-muted">ada@example\.com<\/div>/);
    assert.match(html, /<td>c1<\/td>/, "no author name falls back to the customer id");
    assert.match(html, /Lovely &lt;b&gt;mug&lt;\/b&gt;/);
    assert.match(html, /class="review-approve-btn" data-rev-one="approve" data-review-id="r1"/);
    assert.match(html, /class="review-reject-btn" data-rev-one="reject" data-review-id="r1"/);
    assert.equal((html.match(/data-rev-one=/g) || []).length, 2, "only the pending row has actions");
    assert.match(html, /Visible on storefront/);
    assert.match(html, /Hidden from storefront/);
    assert.match(html, /aria-sort="descending"><button type="button" class="admin-sort-button" data-rev-sort="created_at">Submitted<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg>/);
    assert.match(html, /aria-sort="none"><button type="button" class="admin-sort-button" data-rev-sort="rating">Rating</);
    assert.match(html, /data-rev-page-toggle aria-label="Select all pending reviews on this page" checked>/);
    assert.match(html, /<option value="pending" selected>Pending<\/option>/);
    assert.match(html, /Reviews 1–20 of 45/);
    assert.match(html, /1 selected/);
    assert.deepEqual(grid.selectableIDs(reviews()), ["r1"]);
    const two = reviews();
    two[1].status = "pending";
    assert.match(grid.gridHTML(s, two, 3, { canWrite: true }), /data-rev-page-toggle aria-label="Select all pending reviews on this page" data-indeterminate="1">/);
    assert.match(grid.gridHTML(s, reviews().slice(1), 2, { canWrite: true }), /data-rev-page-toggle aria-label="Select all pending reviews on this page" disabled>/,
        "no pending row: nothing to tick");
    const ro = grid.gridHTML(s, reviews(), 3, { canWrite: false });
    assert.doesNotMatch(ro, /data-rev-row|data-rev-batch|data-rev-page-toggle|data-rev-one|Actions/);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: true }), /colspan="8" class="admin-muted">No reviews found\./);
    assert.match(grid.gridHTML(s, [], 0, { canWrite: false }), /colspan="6" class="admin-muted">No reviews found\./);
});

test("refusalText names reviews by title; doneText", () => {
    const text = grid.refusalText({ error: { message: "2 reviews could not be moderated; nothing was changed", details: { rows: [{ review_id: "r1", message: "review: can only approve a pending review" }, { review_id: "zz", message: "review not found" }] } } }, { r1: "Great" });
    assert.equal(text, "2 reviews could not be moderated; nothing was changed Great: review: can only approve a pending review; zz: review not found.");
    assert.equal(grid.refusalText(null, {}), "Reviews could not be moderated. Nothing was changed.");
    assert.equal(grid.doneText("approve", 1), "Approved 1 review.");
    assert.equal(grid.doneText("reject", 3), "Rejected 3 reviews.");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        postResponse: { data: { moderated: 2, review_ids: ["r1", "r9"] } },
        pages: { 0: reviews(), 20: [{ id: "r9", product_id: "p3", product_name: "Lamp", rating: 3, title: "Ok", status: "pending", created_at: "2025-01-01" }] },
        api: async (url, options) => {
            calls.push({ url, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
            if (options && options.method === "POST") {
                return fake.postResponse;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { reviews: fake.pages[offset] || [], total: 21 } };
        }
    };
    return fake;
}

function mountGrid(fake, confirm) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: fake.api, canWrite: true, confirm, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} });
    return { host, ui };
}

function tick(host, id) {
    const box = host.querySelector('[data-rev-row="' + id + '"]');
    box.checked = true;
    box.dispatchEvent({ type: "change" });
}

function msg(host) {
    return host.querySelector("[data-rev-msg]").innerHTML;
}

test("mount: ticks stay across pages; reject asks, then one POST; selection clears", async () => {
    const fake = fakeAPI();
    const asked = [];
    let answer = false;
    const { host, ui } = mountGrid(fake, (m, o) => { asked.push([m, o]); return Promise.resolve(answer); });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r1"]')));
    tick(host, "r1");
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r9"]')));
    assert.match(fake.calls[1].url, /offset=20&limit=20/);
    assert.equal(fake.calls.length, 2);
    tick(host, "r9");
    assert.deepEqual(ui.state.selected, ["r1", "r9"]);
    assert.match(host.querySelector("[data-rev-count]").innerHTML, /2 selected/);

    host.querySelector('[data-rev-batch="reject"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0][0], "Reject 2 reviews? They will be hidden from the storefront.");
    assert.equal(asked[0][1].danger, true);
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0, "Cancel sends nothing");

    answer = true;
    host.querySelector('[data-rev-batch="reject"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.some((c) => c.method === "POST")));
    const post = fake.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/reviews/batch");
    assert.deepEqual(post.body, { review_ids: ["r1", "r9"], action: "reject" });
    assert.ok(await waitFor(() => /Rejected 2 reviews\./.test(msg(host))));
    assert.deepEqual(ui.state.selected, []);
    assert.equal(fake.calls[fake.calls.length - 1].method, "GET", "the page reloads");
});

test("mount: approve does not ask; a refusal keeps the selection and names the review", async () => {
    const fake = fakeAPI();
    let asked = 0;
    const { host, ui } = mountGrid(fake, () => { asked++; return Promise.resolve(true); });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r1"]')));
    tick(host, "r1");
    fake.postResponse = { error: { message: "1 review could not be moderated; nothing was changed", details: { rows: [{ review_id: "r1", message: "review: can only approve a pending review" }] } } };
    host.querySelector('[data-rev-batch="approve"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Great: review: can only approve a pending review/.test(msg(host))));
    assert.equal(asked, 0);
    assert.deepEqual(ui.state.selected, ["r1"]);
    assert.deepEqual(fake.calls.find((c) => c.method === "POST").body, { review_ids: ["r1"], action: "approve" });

    host.querySelector("[data-rev-clear]").dispatchEvent({ type: "click" });
    assert.deepEqual(ui.state.selected, []);
    assert.equal(host.querySelector("[data-rev-page-toggle]").indeterminate, undefined);
    const head = host.querySelector("[data-rev-page-toggle]");
    head.checked = true;
    head.dispatchEvent({ type: "change" });
    assert.deepEqual(ui.state.selected, ["r1"], "the page toggle skips moderated rows");
});

test("mount: some pending rows ticked sets the header checkbox indeterminate", async () => {
    const fake = fakeAPI();
    fake.pages[0][1].status = "pending";
    const { host } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r1"]')));
    tick(host, "r1");
    assert.equal(host.querySelector("[data-rev-page-toggle]").indeterminate, true);
});

test("mount: per-row approve and reject use the single endpoints; reject asks", async () => {
    const fake = fakeAPI();
    let answer = false;
    const asked = [];
    fake.postResponse = { data: { review: { id: "r1" } } };
    const { host, ui } = mountGrid(fake, (m) => { asked.push(m); return Promise.resolve(answer); });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r1"]')));
    tick(host, "r1");
    host.querySelector('[data-rev-one="reject"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => asked.length === 1));
    assert.equal(asked[0], "Reject this review? It will be hidden from the storefront.");
    await new Promise((r) => setImmediate(r));
    assert.equal(fake.calls.filter((c) => c.method === "POST").length, 0);
    answer = true;
    host.querySelector('[data-rev-one="reject"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Review rejected\./.test(msg(host))));
    assert.equal(fake.calls.find((c) => c.method === "POST").url, "/admin/reviews/r1/reject");
    assert.deepEqual(ui.state.selected, [], "a moderated review leaves the selection");

    await waitFor(() => host.querySelector('[data-rev-one="approve"]'));
    host.querySelector('[data-rev-one="approve"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /Review approved\./.test(msg(host))));
    assert.equal(fake.calls.filter((c) => c.method === "POST")[1].url, "/admin/reviews/r1/approve");
    assert.equal(asked.length, 2, "approve does not ask");

    fake.postResponse = { error: { message: "review was already moderated" } };
    await waitFor(() => host.querySelector('[data-rev-one="approve"]'));
    host.querySelector('[data-rev-one="approve"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /review was already moderated/.test(msg(host))));
});

test("mount: filters, selects, sort and page size reload from the first page", async () => {
    const fake = fakeAPI();
    const { host, ui } = mountGrid(fake);
    assert.ok(await waitFor(() => host.querySelector('[data-pager-page="2"]')));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r9"]')));
    fake.calls.length = 0;
    const rating = host.querySelector('[data-rev-select="rating"]');
    rating.value = "5";
    rating.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 1));
    assert.equal(fake.calls[0].url, "/admin/reviews?offset=0&limit=20&status=pending&rating=5&sort=-created_at");
    await waitFor(() => host.querySelector('[data-pager-page="2"]'));
    host.querySelector('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r9"]')));
    fake.calls.splice(1);
    const author = host.querySelector('[data-rev-filter="author"]');
    author.value = "ada";
    author.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.equal(fake.calls[1].url, "/admin/reviews?offset=0&limit=20&author=ada&status=pending&rating=5&sort=-created_at");
    assert.ok(await waitFor(() => document.activeElement === host.querySelector('[data-rev-filter="author"]')), "focus returns to the filter");
    const status = host.querySelector('[data-rev-select="status"]');
    status.value = "";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 3));
    assert.doesNotMatch(fake.calls[2].url, /status=/);
    await waitFor(() => host.querySelector('[data-rev-sort="rating"]'));
    host.querySelector('[data-rev-sort="rating"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => fake.calls.length === 4));
    assert.match(fake.calls[3].url, /sort=rating$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = host.querySelector("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => fake.calls.length === 5));
    assert.match(fake.calls[4].url, /offset=0&limit=50/);
    assert.equal(ui.state.limit, 50);
});

test("mount: typing again restarts the wait; one request", async () => {
    installPickerDOM();
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const host = document.createElement("div");
    grid.mount({ host, api: fake.api, canWrite: false, setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-filter="product"]') && fake.calls.length === 1 && host.querySelector("[data-link]")));
    const input = host.querySelector('[data-rev-filter="product"]');
    input.value = "m";
    input.dispatchEvent({ type: "input" });
    input.value = "mu";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    timers[1]();
    assert.ok(await waitFor(() => fake.calls.length === 2));
    assert.match(fake.calls[1].url, /&product=mu&/);
});

test("mount: reads the view from the query and reports it after each load; a page past the end goes to the last page", async () => {
    installPickerDOM();
    const fake = fakeAPI();
    const states = [];
    const host = document.createElement("div");
    grid.mount({ host, api: fake.api, canWrite: false, query: new URLSearchParams("author=ada&page=9"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => fake.calls.length === 2 && states.length === 1));
    assert.match(fake.calls[0].url, /^\/admin\/reviews\?offset=160&limit=20&author=ada&/);
    assert.match(fake.calls[1].url, /^\/admin\/reviews\?offset=20&limit=20&author=ada&/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?author=ada&page=2"]);
    await waitFor(() => host.querySelector('[data-rev-select="status"]'));
    const status = host.querySelector('[data-rev-select="status"]');
    status.value = "";
    status.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => states.length === 2));
    assert.equal(states[1], "?author=ada&status=all");
});

test("mount: errors; an emptied last page steps back; a late answer is dropped", async () => {
    installPickerDOM();
    const pending = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, api: () => new Promise((resolve) => pending.push(resolve)), canWrite: true });
    ui.reload();
    pending[1]({ data: { reviews: reviews(), total: 3 } });
    assert.ok(await waitFor(() => host.querySelector('[data-rev-row="r1"]')));
    pending[0]({ data: { reviews: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.ok(host.querySelector('[data-rev-row="r1"]'), "the older answer does not replace the page");

    ui.state.offset = 20;
    ui.reload();
    pending[2]({ data: { reviews: [], total: 3 } });
    assert.ok(await waitFor(() => pending.length === 4));
    assert.equal(ui.state.offset, 0);
    pending[3]({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /Your account does not have products access\./.test(host.innerHTML + host.querySelector("[data-rev-grid]").innerHTML)));
    ui.reload();
    pending[4]({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(host.querySelector("[data-rev-grid]").innerHTML)));
});

test("admin.js mounts the reviews grid; the product panel filters on the server", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const render = src.slice(src.indexOf("function renderReviewsGrid("), src.indexOf("function setupProductExtensionsPanel("));
    assert.match(render, /ShopandaReviewsGrid\.mount\(\{/);
    assert.match(render, /canWrite: userHasPermission\("products\.write"\)/);
    assert.match(render, /query: new URLSearchParams\(location\.search\)/);
    assert.match(render, /routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, "", routedURL\);/);
    assert.match(render, /confirm: confirmAdmin/);
    const panel = src.slice(src.indexOf("function setupProductReviewsPanel("), src.indexOf("function renderPagesGrid("));
    assert.match(panel, /"\/admin\/reviews\?product_id=" \+ encodeURIComponent\(productID\)/);
    assert.match(panel, /&status=approved&offset=0&limit=1/);
    assert.match(panel, /&status=pending&offset=0&limit=1/);
    assert.doesNotMatch(src, /filterReviewsByProduct/);
});
