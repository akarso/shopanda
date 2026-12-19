"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_icon_button.js");
require("./dist/product_grid_picker.js");
require("./dist/admin_status.js");
require("./dist/admin_pager.js");
const grid = require("./dist/audit_log_grid.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");

const fmt = (v) => (v ? "T:" + v : "");
const baseView = (extra) => Object.assign({ open: {}, formatTime: fmt }, extra);

function entries() {
    return [
        { id: "e1", created_at: "c1", admin_id: "u1", admin_name: "Zoe <A>", admin_email: "zoe@ex.test", action: "price.update", resource_type: "price", resource_id: "p1",
          result: "error", error: "price must be <positive>", store_id: "eu", language: "en", currency: "EUR", metadata: { amount: -1, nested: { a: [1, "x"] }, "b<k>": "v<" } },
        { id: "e2", created_at: "c2", admin_id: "system", action: "cache.clear", resource_type: "", resource_id: "", result: "success" }
    ];
}

test("queryURL and exportURL: hide views by default; filters; text from two characters", () => {
    const s = grid.createState();
    assert.equal(grid.queryURL(s), "/admin/audit?offset=0&limit=20&exclude_reads=true&sort=-created_at");
    assert.equal(grid.exportURL(s, "csv"), "/admin/audit/export?format=csv&exclude_reads=true");
    Object.assign(s, { action_search: " price & ", resource_type: "a&b", result: "error", resource: " p 1 ", admin: " zoe@ex ", from: "2026-12-01", to: "2026-12-02", hideViews: false, offset: 40 });
    assert.equal(grid.queryURL(s), "/admin/audit?offset=40&limit=20&resource_type=a%26b&result=error&action_search=price%20%26&resource=p%201&admin=zoe%40ex&from=2026-12-01&to=2026-12-02&sort=-created_at");
    assert.equal(grid.exportURL(s, "json"), "/admin/audit/export?format=json&resource_type=a%26b&result=error&action_search=price%20%26&resource=p%201&admin=zoe%40ex&from=2026-12-01&to=2026-12-02");
    s.admin = " z ";
    s.resource = "p";
    s.action_search = "c ";
    assert.doesNotMatch(grid.queryURL(s), /admin=|resource=|action_search=/, "text filters start at two characters");
});

test("sortBy: time newest first, the others A to Z; a second click reverses", () => {
    const s = grid.createState();
    s.offset = 40;
    grid.sortBy(s, "action");
    assert.deepEqual([s.sort, s.desc, s.offset], ["action", false, 0]);
    grid.sortBy(s, "action");
    assert.equal(s.desc, true);
    grid.sortBy(s, "admin");
    assert.equal(s.desc, false, "a new column sorts A to Z");
    grid.sortBy(s, "created_at");
    assert.equal(s.desc, true, "time sorts newest first");
    grid.sortBy(s, "created_at");
    assert.equal(s.desc, false);
    assert.match(grid.queryURL(s), /sort=created_at$/);
});

test("stateQuery and stateFromQuery: the view round-trips; the admin filter stays out", () => {
    const q = (s) => new URLSearchParams(s);
    assert.equal(grid.stateQuery(grid.createState()), "");
    const s = grid.stateFromQuery(q("action_search=price&resource_type=price&resource=Red%20kettle&result=error&from=2026-12-01&to=2026-12-31&views=1&sort=admin&size=50&page=3&admin=zoe"));
    assert.deepEqual([s.action_search, s.resource_type, s.resource, s.result, s.from, s.to, s.hideViews, s.sort, s.desc, s.limit, s.offset, s.admin],
        ["price", "price", "Red kettle", "error", "2026-12-01", "2026-12-31", false, "admin", false, 50, 100, ""]);
    assert.equal(grid.stateQuery(s), "?resource_type=price&result=error&action_search=price&resource=Red%20kettle&from=2026-12-01&to=2026-12-31&views=1&sort=admin&size=50&page=3");
    s.admin = "zoe@ex.test";
    s.resource = "  ";
    s.action_search = " ";
    assert.doesNotMatch(grid.stateQuery(s), /admin=|zoe|resource=|action_search=/);
    s.resource = " p 2 ";
    s.action_search = " a.b ";
    assert.match(grid.stateQuery(s), /action_search=a\.b&resource=p%202&/);
    const old = grid.stateFromQuery(q("action=a.b&resource_id=p1"));
    assert.deepEqual([old.action_search, old.resource], ["a.b", "p1"], "PR-1918i links still open their view");
    assert.equal(grid.stateQuery(old), "?action_search=a.b&resource=p1");
    const both = grid.stateFromQuery(q("action=a.b&action_search=c.d&resource_id=p1&resource=p2"));
    assert.deepEqual([both.action_search, both.resource], ["c.d", "p2"], "the new names win");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-created_at"))), "");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=created_at"))), "?sort=created_at");
    assert.equal(grid.stateQuery(grid.stateFromQuery(q("sort=-result"))), "?sort=-result");
    assert.deepEqual(grid.stateFromQuery(q("result=success&from=2026-1-1&to=x&views=0&sort=resource&size=7&page=1.5")), grid.createState());
    assert.equal(grid.stateFromQuery(q("page=0")).offset, 0);
    assert.equal(grid.stateFromQuery(q("page=2")).offset, 20);
    assert.equal(grid.stateFromQuery(q("sort=--admin")).sort, "created_at");
    assert.equal(grid.stateFromQuery(q("from=2026-12-011&to=x2026-12-01")).from + grid.stateFromQuery(q("to=x2026-12-01")).to, "", "only a whole day is read");
});

test("formatTime and retentionText", () => {
    assert.equal(grid.formatTime("", "UTC"), "");
    assert.equal(grid.formatTime(null, "UTC"), "", "no time is not 1970");
    assert.equal(grid.formatTime("nope", "UTC"), "nope");
    const at = "2026-12-01T23:30:00Z";
    assert.equal(grid.formatTime(at, "UTC"), new Date(at).toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", timeZone: "UTC" }));
    assert.notEqual(grid.formatTime(at, "Asia/Tokyo"), grid.formatTime(at, "UTC"), "the shop time zone is used");
    assert.equal(grid.formatTime(at, ""), new Date(at).toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" }));
    assert.equal(grid.formatTime(at, "Not/AZone"), "2026-12-01T23:30:00.000Z", "an unknown zone falls back to UTC ISO");
    assert.equal(grid.retentionText(90), "Entries older than 90 days are removed automatically.");
    assert.equal(grid.retentionText(1), "Entries older than 1 day are removed automatically.");
    assert.equal(grid.retentionText(0), "Entries are kept until they are removed.");
    assert.equal(grid.retentionText(undefined), "Entries are kept until they are removed.");
    assert.equal(grid.retentionText(-3), "Entries are kept until they are removed.");
});

test("gridHTML: columns, admin names, escaping, the detail row, selects, sort heads, pager, states", () => {
    const s = grid.createState();
    s.resource_type = "old";
    const html = grid.gridHTML(s, entries(), 45, baseView({ facets: { actions: ["cache.clear", "price.update"], resource_types: ["price"] }, timeZone: "Europe/Warsaw" }));
    assert.match(html, /<tr><td>T:c1<\/td><td>Zoe &lt;A&gt;<br><span class="admin-muted">zoe@ex\.test<\/span><\/td><td><code>price\.update<\/code><\/td><td>price #p1<\/td><td>eu \/ en \/ EUR<\/td><td><span class="badge badge-danger">error<\/span><\/td><td><button type="button" class="secondary outline" data-audit-open="e1" aria-expanded="false" aria-controls="audit-detail-e1">Details<\/button><\/td><\/tr>/);
    assert.match(html, /<tr><td>T:c2<\/td><td><span class="admin-muted">system<\/span><\/td><td><code>cache\.clear<\/code><\/td><td>—<\/td><td>—<\/td><td><span class="badge badge-success">success<\/span><\/td>/);
    assert.doesNotMatch(html, /admin-audit-detail/, "details are closed");
    assert.match(html, /<label>Action \(name or code\)<input type="search" data-audit-filter="action_search" value="" autocomplete="off" list="audit-action-list"><\/label><datalist id="audit-action-list"><option value="cache\.clear"><\/option><option value="price\.update"><\/option><\/datalist>/);
    assert.match(html, /<select data-audit-select="resource_type"><option value="">All<\/option><option value="price">price<\/option><option value="old" selected>old<\/option><\/select>/);
    assert.match(html, /<label>Resource \(ID or name\)<input type="search" data-audit-filter="resource" value="" autocomplete="off"><\/label>/);
    assert.match(html, /<select data-audit-select="result"><option value="" selected>All<\/option><option value="error">Errors only<\/option><\/select>/);
    assert.match(html, /<input type="checkbox" data-audit-views checked> Hide views/);
    assert.match(html, /<input type="date" data-audit-date="from" value="">/);
    assert.match(html, /Dates and times are in the shop time zone \(Europe\/Warsaw\)\./);
    assert.match(html, /<th scope="col" aria-sort="descending"><button type="button" class="admin-sort-button" data-audit-sort="created_at">Time<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-down"><\/use><\/svg><\/button><\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-audit-sort="admin">Admin<\/button><\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-audit-sort="action">Action<\/button><\/th><th scope="col">Resource<\/th><th scope="col">Scope<\/th><th scope="col" aria-sort="none"><button type="button" class="admin-sort-button" data-audit-sort="result">Result<\/button><\/th><th scope="col" aria-label="Details"><\/th>/);
    assert.match(html, /Entries 1–20 of 45/);
    assert.match(html, /aria-label="Audit log pages"/);

    const open = grid.gridHTML(s, entries(), 2, baseView({ open: { e1: true }, copied: { id: "e1", text: "Copied." } }));
    assert.match(open, /aria-expanded="true" aria-controls="audit-detail-e1">Hide details<\/button><\/td><\/tr><tr class="admin-audit-detail"><td colspan="7" id="audit-detail-e1"><p><strong>Error:<\/strong> price must be &lt;positive&gt;<\/p><dl class="admin-dl"><dt>amount<\/dt><dd>-1<\/dd><dt>b&lt;k&gt;<\/dt><dd>v&lt;<\/dd><dt>nested<\/dt><dd>\{&quot;a&quot;:\[1,&quot;x&quot;\]\}<\/dd><\/dl><p><button type="button" class="secondary" data-audit-copy="e1">Copy as JSON<\/button> <span role="status" aria-live="polite">Copied\.<\/span><\/p><\/td><\/tr>/);
    assert.doesNotMatch(open, /Dates and times are in/, "no zone, no note");
    const bare = grid.gridHTML(s, [{ id: "x", result: "success", metadata: {} }, { id: "y", result: "success", metadata: null }, { id: "z", error: "only<", result: "error" }], 3,
        baseView({ open: { x: true, y: true, z: true }, copied: { id: "q", text: "Copied." } }));
    assert.equal((bare.match(/No details were recorded\./g) || []).length, 2, "empty or missing details say so");
    assert.match(bare, /<p><strong>Error:<\/strong> only&lt;<\/p><p><button/, "an error alone shows no empty-details note");
    assert.doesNotMatch(bare, />Copied\.</, "only the copied row says so");
    assert.match(bare, /<td colspan="7" id="audit-detail-x"><p class="admin-muted">No details/);
    assert.match(grid.gridHTML(s, [{ id: "a", admin_email: "only@ex.test", admin_id: "u" }], 1, baseView()), /<td>only@ex\.test<\/td>/, "an email alone is shown without a second line");
    assert.match(grid.gridHTML(s, [{ id: "a", admin_name: "A", admin_email: "a<b>@ex" }], 1, baseView()), /<br><span class="admin-muted">a&lt;b&gt;@ex<\/span>/);
    assert.match(grid.gridHTML(s, [{ id: "a", resource_type: "t<", resource_id: "<i>" }], 1, baseView()), /<td>t&lt; #&lt;i&gt;<\/td>/);
    assert.match(grid.gridHTML(s, [{ id: "a", metadata: "text" }], 1, baseView({ open: { a: true } })), /No details were recorded\./, "details that are not an object are not listed");
    assert.match(grid.gridHTML(s, [{ id: "a", metadata: { gone: null, n: 0, b: false } }], 1, baseView({ open: { a: true } })), /<dt>b<\/dt><dd>false<\/dd><dt>gone<\/dt><dd>null<\/dd><dt>n<\/dt><dd>0<\/dd>/);
    const kept = grid.createState();
    kept.resource_type = "price";
    assert.equal((grid.gridHTML(kept, [], 0, baseView({ facets: { actions: [], resource_types: ["price"] } })).match(/value="price"/g) || []).length, 1, "a value in the log is listed once");
    assert.match(grid.gridHTML(kept, [], 0, baseView({ facets: { actions: [], resource_types: ['a"<b>'] } })), /<option value="a&quot;&lt;b&gt;">a&quot;&lt;b&gt;<\/option>/);
    const named = grid.gridHTML(kept, [], 0, baseView({ facets: { actions: ["cache.clear", "a<b", "x.y", "toString"], resource_types: [], action_labels: { "cache.clear": "Cache cleared", "a<b": "A & <B>", "z.z": "Unused" } } }));
    assert.match(named, /<datalist id="audit-action-list"><option value="Cache cleared">cache\.clear<\/option><option value="A &amp; &lt;B&gt;">a&lt;b<\/option><option value="x\.y"><\/option><option value="toString"><\/option><\/datalist>/, "names suggested, the code beside; the code where there is none");
    assert.doesNotMatch(named, /Unused/, "only logged actions are suggested");
    assert.match(grid.gridHTML(kept, [], 0, baseView({ facets: { actions: ["a.b"], resource_types: [], action_labels: "x" } })), /<option value="a\.b"><\/option>/, "labels that are not an object are ignored");
    assert.match(grid.gridHTML(kept, [], 0, baseView({ facets: { actions: ["a.b"], resource_types: [], action_labels: null } })), /<option value="a\.b"><\/option>/);
    assert.match(grid.gridHTML(kept, [], 0, baseView({ timeZone: "<z>" })), /shop time zone \(&lt;z&gt;\)/);
    assert.match(grid.gridHTML(s, [{ id: "a", admin_name: "Ann", admin_id: "u" }], 1, baseView()), /<td>Ann<\/td>/);
    assert.match(grid.gridHTML(s, [{ id: "a", resource_type: "cache" }], 1, baseView()), /<td>cache<\/td>/);
    assert.match(grid.gridHTML(s, [{ id: 'a"<b>' }], 1, baseView()), /data-audit-open="a&quot;&lt;b&gt;"[^>]*aria-controls="audit-detail-a&quot;&lt;b&gt;"/);
    assert.match(grid.gridHTML(s, [{ id: "a", action: "x<y" }], 1, baseView()), /<code>x&lt;y<\/code>/);
    assert.match(grid.gridHTML(s, [{ id: "a", admin_id: "<s>" }], 1, baseView()), /admin-muted">&lt;s&gt;</);
    assert.match(grid.gridHTML(s, [{ id: "a" }], 1, baseView()), /admin-muted">—</);

    s.sort = "action";
    s.desc = false;
    s.offset = 20;
    s.admin = 'x"y&z';
    s.action_search = "<a>";
    s.resource = '"r"';
    s.from = "2026-12-01";
    s.hideViews = false;
    s.result = "error";
    const other = grid.gridHTML(s, [], 45, baseView());
    assert.match(other, /aria-sort="ascending"><button type="button" class="admin-sort-button" data-audit-sort="action">Action<svg class="admin-icon admin-sort-mark" aria-hidden="true" focusable="false"><use href="\/admin\/icons\.svg#arrow-up"><\/use><\/svg>/);
    assert.match(other, /data-audit-filter="admin" value="x&quot;y&amp;z"/);
    assert.match(other, /data-audit-filter="action_search" value="&lt;a&gt;"/);
    assert.match(other, /data-audit-filter="resource" value="&quot;r&quot;"/);
    assert.match(other, /data-audit-date="from" value="2026-12-01"/);
    assert.match(other, /<input type="checkbox" data-audit-views> Hide views/);
    assert.match(other, /<option value="error" selected>Errors only/);
    assert.match(other, /<option value="old" selected>/, "a value from the address stays without facets");
    assert.match(other, /<datalist id="audit-action-list"><\/datalist>/, "no facets, no suggestions");
    assert.match(other, /colspan="7" class="admin-muted">No audit entries found\.<\/td>/);
    assert.match(other, /Entries 21–40 of 45/);
    s.hideViews = true;
    s.resource_type = "";
    assert.match(grid.gridHTML(s, [], 0, baseView()), /No audit entries found\. Views are hidden; untick Hide views to see them\./);
    assert.match(grid.gridHTML(s, [], 0, baseView({ loading: true })), /colspan="7">Loading…/);
    assert.match(grid.gridHTML(s, [], 0, baseView({ loading: true, error: "x<y" })), /colspan="7" role="alert">x&lt;y</, "an error beats loading");
    assert.match(grid.gridHTML(s, [], 0, baseView({ facets: { actions: "x", resource_types: null } })), /<select data-audit-select="resource_type"><option value="" selected>All<\/option><\/select>/);
});

test("gridHTML: action names, links to objects that exist, the request id", () => {
    const s = grid.createState();
    const cell = (entry) => {
        const html = grid.gridHTML(s, [Object.assign({ id: "a", result: "success" }, entry)], 1, baseView());
        return html.split("<tbody><tr>")[1].split("</td>").slice(2, 4).map((c) => c.replace(/^<td>/, ""));
    };
    assert.deepEqual(cell({ action: "price.update", action_label: "Price <changed>" }), ['Price &lt;changed&gt;<br><code class="admin-muted">price.update</code>', "—"]);
    assert.deepEqual(cell({ action: "x.y" })[0], "<code>x.y</code>", "no name, the code alone");
    assert.equal(cell({ action: "a<b", action_label: "A" })[0], 'A<br><code class="admin-muted">a&lt;b</code>');
    assert.equal(cell({ resource_type: "page", resource_id: "<i>", resource_exists: true, resource_name: "P" })[1],
        '<a href="/admin/content/pages/%3Ci%3E" data-link>P</a><br><span class="admin-muted">page #&lt;i&gt;</span>');
    assert.equal(cell({ resource_type: "product", resource_id: "p 1/2", resource_exists: true, resource_name: "Red <kettle>" })[1],
        '<a href="/admin/products/p%201%2F2" data-link>Red &lt;kettle&gt;</a><br><span class="admin-muted">product #p 1/2</span>');
    assert.equal(cell({ resource_type: "customer", resource_id: "c1", resource_exists: true })[1], '<a href="/admin/customers/c1" data-link>customer #c1</a>', "no name, the type and id");
    assert.equal(cell({ resource_type: "product", resource_id: "p1", resource_name: "Gone" })[1], "product #p1", "a deleted object is not linked");
    assert.equal(cell({ resource_type: "price", resource_id: "p1", resource_exists: true })[1], "price #p1", "a type without a screen is not linked");
    assert.equal(cell({ resource_type: "toString", resource_id: "p1", resource_exists: true })[1], "toString #p1");
    assert.equal(cell({ resource_type: "product", resource_id: "", resource_exists: true })[1], "product", "no id, no link");
    assert.equal(cell({ resource_type: "", resource_id: "", resource_exists: true })[1], "—");
    const want = { product: "/admin/products/", category: "/admin/categories/", order: "/admin/orders/", page: "/admin/content/pages/",
        promotion: "/admin/marketing/promotions/", coupon: "/admin/marketing/coupons/", content_block: "/admin/content/blocks/",
        "return": "/admin/sales/returns/", customer: "/admin/customers/", job: "/admin/operations/jobs/" };
    assert.deepEqual(grid.LINKS, want);
    Object.keys(want).forEach((typ) => {
        assert.match(cell({ resource_type: typ, resource_id: "i", resource_exists: true })[1], new RegExp('^<a href="' + want[typ] + 'i" data-link>'), typ);
    });

    const detail = (meta, extra) => grid.gridHTML(s, [Object.assign({ id: "a", result: "success", metadata: meta }, extra)], 1, baseView({ open: { a: true } }));
    const req = detail({ request_id: "r<1>", amount: 2 });
    assert.match(req, /id="audit-detail-a"><p><strong>Request ID:<\/strong> <code>r&lt;1&gt;<\/code><\/p><dl class="admin-dl"><dt>amount<\/dt><dd>2<\/dd><\/dl>/);
    assert.doesNotMatch(req, /<dt>request_id/, "the request id is not listed twice");
    const only = detail({ request_id: "r1" });
    assert.match(only, /<code>r1<\/code><\/p><p><button/, "a request id alone");
    assert.doesNotMatch(only, /admin-dl|No details were recorded/);
    assert.match(detail({ request_id: "" }), /No details were recorded/, "an empty request id is no detail");
    assert.match(detail({ request_id: "r1" }, { error: "boom" }), /<p><strong>Error:<\/strong> boom<\/p><p><strong>Request ID:/, "the error first");
});

function fakeAPI() {
    const calls = [];
    const fake = {
        calls,
        pages: { 0: entries(), 20: [{ id: "e3", action: "page.update", result: "success" }] },
        facets: { data: { actions: ["cache.clear", "price.update"], resource_types: ["price"] } },
        api: async (url) => {
            calls.push(url);
            if (url === "/admin/audit/facets") {
                return fake.facets;
            }
            const offset = Number(url.match(/offset=(\d+)/)[1]);
            return { data: { entries: fake.pages[offset] || [], total: 21, time_zone: "UTC", retention_days: 30 } };
        }
    };
    return fake;
}

function mountGrid(fake, extra) {
    installPickerDOM();
    const host = document.createElement("div");
    const ui = grid.mount(Object.assign({ host, api: fake.api, setTimeout: (fn) => { fn(); return 1; }, clearTimeout: () => {} }, extra));
    return { host, ui };
}

const lists = (fake) => fake.calls.filter((u) => u.startsWith("/admin/audit?"));

test("mount: loads the page and the facets; filters, dates, views, sort, page and size reload", async () => {
    const fake = fakeAPI();
    const metas = [];
    const { host, ui } = mountGrid(fake, { onMeta: (m) => metas.push(m) });
    assert.match(host.innerHTML, /Loading…/);
    assert.ok(await waitFor(() => /price must be/.test(host.innerHTML) === false && /Zoe/.test(host.innerHTML) && /<option value="cache\.clear">/.test(host.innerHTML)));
    assert.deepEqual(fake.calls.slice(0, 2).sort(), ["/admin/audit/facets", "/admin/audit?offset=0&limit=20&exclude_reads=true&sort=-created_at"].sort());
    assert.deepEqual(metas, [{ retentionDays: 30, timeZone: "UTC" }]);
    assert.match(host.innerHTML, /shop time zone \(UTC\)/);
    const at = (sel) => host.querySelector(sel);
    at('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /page\.update/.test(host.innerHTML)));
    assert.match(lists(fake)[1], /offset=20&limit=20/);
    const sel = at('[data-audit-select="resource_type"]');
    sel.value = "price";
    sel.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => lists(fake).length === 3));
    assert.equal(lists(fake)[2], "/admin/audit?offset=0&limit=20&resource_type=price&exclude_reads=true&sort=-created_at");
    await waitFor(() => /Zoe/.test(host.innerHTML));
    at('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => lists(fake).length === 4));
    const from = at('[data-audit-date="from"]');
    from.value = "2026-12-01";
    from.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => lists(fake).length === 5));
    assert.match(lists(fake)[4], /offset=0&.*&from=2026-12-01&exclude_reads=true/);
    await waitFor(() => at('[data-audit-date="to"]'));
    const to = at('[data-audit-date="to"]');
    to.value = "12/02/2026";
    to.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => lists(fake).length === 6));
    assert.doesNotMatch(lists(fake)[5], /to=/, "a date that is not a day is ignored");
    await waitFor(() => /Zoe/.test(host.innerHTML));
    at('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => lists(fake).length === 7));
    const views = at("[data-audit-views]");
    views.checked = false;
    views.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => lists(fake).length === 8));
    assert.doesNotMatch(lists(fake)[7], /exclude_reads/);
    assert.match(lists(fake)[7], /offset=0&/);
    assert.equal(ui.state.hideViews, false);
    assert.ok(await waitFor(() => document.activeElement === at("[data-audit-views]")), "focus returns to the box");
    await waitFor(() => /Zoe/.test(host.innerHTML));
    at('[data-pager-page="2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => lists(fake).length === 9));
    const admin = at('[data-audit-filter="admin"]');
    admin.value = "zo";
    admin.dispatchEvent({ type: "input" });
    assert.ok(await waitFor(() => lists(fake).length === 10));
    assert.match(lists(fake)[9], /offset=0&.*&admin=zo&/);
    assert.ok(await waitFor(() => document.activeElement === at('[data-audit-filter="admin"]')), "focus returns to the filter");
    at('[data-audit-sort="result"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => lists(fake).length === 11));
    assert.match(lists(fake)[10], /sort=result$/);
    await waitFor(() => host.querySelector("[data-pager-size]"));
    const size = at("[data-pager-size]");
    size.value = "50";
    size.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => lists(fake).length === 12));
    assert.match(lists(fake)[11], /offset=0&limit=50/);
    assert.equal(ui.exportURL("csv"), "/admin/audit/export?format=csv&resource_type=price&admin=zo&from=2026-12-01");
    assert.equal(fake.calls.filter((u) => u === "/admin/audit/facets").length, 1, "facets load once");
});

test("mount: details open and close by button, keep focus; Copy as JSON", async () => {
    const fake = fakeAPI();
    const copies = [];
    let answer = Promise.resolve();
    const { host } = mountGrid(fake, { copy: (text) => { copies.push(text); return answer; } });
    assert.ok(await waitFor(() => host.querySelector('[data-audit-open="e1"]')));
    host.querySelector('[data-audit-open="e1"]').dispatchEvent({ type: "click" });
    assert.match(host.innerHTML, /aria-expanded="true" aria-controls="audit-detail-e1">Hide details/);
    assert.match(host.innerHTML, /<strong>Error:<\/strong> price must be &lt;positive&gt;/);
    assert.equal(document.activeElement, host.querySelector('[data-audit-open="e1"]'), "focus stays on the button");
    host.querySelector('[data-audit-open="e2"]').dispatchEvent({ type: "click" });
    assert.match(host.innerHTML, /id="audit-detail-e1"/, "several rows can be open");
    assert.match(host.innerHTML, /id="audit-detail-e2"/);
    host.querySelector('[data-audit-copy="e1"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /data-audit-copy="e1">Copy as JSON<\/button> <span role="status" aria-live="polite">Copied\./.test(host.innerHTML)));
    assert.deepEqual(JSON.parse(copies[0]), entries()[0]);
    assert.equal(copies[0], JSON.stringify(entries()[0], null, 2));
    answer = Promise.reject(new Error("denied"));
    answer.catch(() => {});
    host.querySelector('[data-audit-copy="e2"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => /data-audit-copy="e2">Copy as JSON<\/button> <span role="status" aria-live="polite">Could not copy\./.test(host.innerHTML)));
    assert.deepEqual(JSON.parse(copies[1]), entries()[1], "the row's own entry is copied");
    assert.doesNotMatch(host.innerHTML, />Copied\.</, "the status moves to the last row copied");
    host.querySelector('[data-audit-open="e1"]').dispatchEvent({ type: "click" });
    assert.doesNotMatch(host.innerHTML, /id="audit-detail-e1"/);
    assert.match(host.innerHTML, /aria-expanded="false" aria-controls="audit-detail-e1">Details/);
    assert.match(host.innerHTML, /id="audit-detail-e2"/);

    const plain = mountGrid(fakeAPI());
    assert.ok(await waitFor(() => plain.host.querySelector('[data-audit-open="e1"]')));
    plain.host.querySelector('[data-audit-open="e1"]').dispatchEvent({ type: "click" });
    plain.host.querySelector('[data-audit-copy="e1"]').dispatchEvent({ type: "click" });
    assert.match(plain.host.innerHTML, /Copying is not available here\./);
    const noPromise = mountGrid(fakeAPI(), { copy: () => true });
    assert.ok(await waitFor(() => noPromise.host.querySelector('[data-audit-open="e1"]')));
    noPromise.host.querySelector('[data-audit-open="e1"]').dispatchEvent({ type: "click" });
    noPromise.host.querySelector('[data-audit-copy="e1"]').dispatchEvent({ type: "click" });
    assert.match(noPromise.host.innerHTML, /Copying is not available here\./);
});

test("mount: typing again restarts the wait; one request", async () => {
    const fake = fakeAPI();
    const timers = [];
    const cancelled = [];
    const { host } = mountGrid(fake, { setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout: (id) => cancelled.push(id) });
    assert.ok(await waitFor(() => lists(fake).length === 1 && host.querySelector("[data-audit-filter]")));
    const input = host.querySelector('[data-audit-filter="resource"]');
    input.value = "p";
    input.dispatchEvent({ type: "input" });
    input.value = "p1";
    input.dispatchEvent({ type: "input" });
    assert.deepEqual(cancelled, [1]);
    assert.equal(lists(fake).length, 1, "nothing is asked before the wait ends");
    timers[1]();
    assert.ok(await waitFor(() => lists(fake).length === 2));
    assert.match(lists(fake)[1], /&resource=p1&/);
});

test("mount: reads the view from the query and reports it; a page past the end goes to the last page", async () => {
    const fake = fakeAPI();
    const states = [];
    const { ui } = mountGrid(fake, { query: new URLSearchParams("result=error&page=9&admin=zoe"), onState: (qs) => states.push(qs) });
    assert.ok(await waitFor(() => lists(fake).length === 2 && states.length === 1));
    assert.match(lists(fake)[0], /offset=160&limit=20&result=error&exclude_reads=true/);
    assert.doesNotMatch(lists(fake)[0], /admin=/, "the admin filter is not read from the address");
    assert.match(lists(fake)[1], /offset=20&limit=20&result=error/, "21 rows: page 2 is the last");
    assert.deepEqual(states, ["?result=error&page=2"]);
    ui.reload();
    assert.ok(await waitFor(() => lists(fake).length === 3 && states.length === 2));
    assert.equal(lists(fake)[2], lists(fake)[1], "reload keeps the view");
});

test("mount: errors; stale answers are dropped; facets that fail or are not lists", async () => {
    installPickerDOM();
    const pending = [];
    const metas = [];
    const host = document.createElement("div");
    const ui = grid.mount({ host, onMeta: (m) => metas.push(m), api: (url) => url === "/admin/audit/facets" ? Promise.reject(new Error("no")) : new Promise((resolve, reject) => pending.push({ resolve, reject })) });
    ui.reload();
    pending[1].resolve({ data: { entries: entries(), total: 2, time_zone: 7 } });
    assert.ok(await waitFor(() => /Zoe/.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /shop time zone/, "a time zone that is not a string is ignored");
    assert.deepEqual(metas, [{ retentionDays: 0, timeZone: "" }]);
    pending[0].reject(new Error("late"));
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /Zoe/, "a late failure does not replace the page");
    ui.reload();
    ui.reload();
    pending[3].resolve({ data: { entries: entries(), total: 2 } });
    assert.ok(await waitFor(() => pending.length === 4 && /Zoe/.test(host.innerHTML)));
    pending[2].resolve({ data: { entries: [], total: 0 } });
    await new Promise((r) => setTimeout(r, 5));
    assert.match(host.innerHTML, /Zoe/, "the older answer does not replace the page");
    assert.equal(metas.length, 2, "a dropped answer reports nothing");
    ui.reload();
    pending[4].resolve({ error: { code: "forbidden" } });
    assert.ok(await waitFor(() => /role="alert">Your account does not have audit log access\./.test(host.innerHTML)));
    ui.reload();
    pending[5].resolve({ error: { message: "boom" } });
    assert.ok(await waitFor(() => /role="alert">boom</.test(host.innerHTML)));
    ui.reload();
    pending[6].resolve({ data: { entries: entries(), total: 30, time_zone: "UTC" } });
    assert.ok(await waitFor(() => /Entries 1–20 of 30/.test(host.innerHTML)));
    ui.reload();
    pending[7].reject(new Error("net"));
    assert.ok(await waitFor(() => /role="alert">Failed to load audit log\.</.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /of 30/, "an error clears the total");
    ui.reload();
    pending[8].resolve({ data: { entries: entries(), total: 30 } });
    assert.ok(await waitFor(() => /of 30/.test(host.innerHTML)));
    ui.reload();
    pending[9].resolve({ data: {} });
    assert.ok(await waitFor(() => /role="alert">Failed to load audit log\.</.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /of 30|Zoe/, "a bad answer clears the page");
    ui.reload();
    pending[10].resolve(null);
    assert.ok(await waitFor(() => pending.length === 11 && /Failed to load audit log\./.test(host.innerHTML)));
    ui.reload();
    pending[11].resolve({ data: { entries: entries(), total: "x" } });
    assert.ok(await waitFor(() => /Zoe/.test(host.innerHTML)));
    assert.doesNotMatch(host.innerHTML, /of x|NaN/);
    assert.match(host.innerHTML, /<datalist id="audit-action-list"><\/datalist><label>Resource type<select data-audit-select="resource_type"><option value="" selected>All<\/option><\/select>/, "failed facets leave All");

    const fake = fakeAPI();
    fake.facets = { data: { actions: ["a"] } };
    const half = mountGrid(fake);
    assert.ok(await waitFor(() => /Zoe/.test(half.host.innerHTML)));
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(half.host.innerHTML, /<option value="a">/, "facets without both lists are ignored");
    const other2 = fakeAPI();
    other2.facets = { data: { resource_types: ["r"] } };
    const half2 = mountGrid(other2);
    assert.ok(await waitFor(() => /Zoe/.test(half2.host.innerHTML)));
    await new Promise((r) => setTimeout(r, 5));
    assert.doesNotMatch(half2.host.innerHTML, /<option value="r">/, "facets without actions are ignored");
    fake.facets = { data: { actions: ["a"], resource_types: ["r"] } };
    const late = fakeAPI();
    let release;
    late.api = ((inner) => async (url) => {
        if (url === "/admin/audit/facets") {
            await new Promise((r) => { release = r; });
            return { data: { actions: ["late.action"], resource_types: [] } };
        }
        return inner(url);
    })(late.api);
    const order = mountGrid(late);
    assert.ok(await waitFor(() => /Zoe/.test(order.host.innerHTML)));
    order.host.querySelector('[data-audit-open="e1"]').dispatchEvent({ type: "click" });
    release();
    assert.ok(await waitFor(() => /<option value="late\.action">/.test(order.host.innerHTML)));
    assert.match(order.host.innerHTML, /id="audit-detail-e1"/, "facets arriving keep the rows and open details");
});

test("admin.js mounts the grid with retention, copy and filtered exports", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const page = src.slice(src.indexOf("function renderAuditLogPage("), src.indexOf("// renderReturnsGrid mounts"));
    assert.match(page, /Every change made in the admin \(and every attempt that failed\), with who made it and when\./);
    assert.match(page, /var auditGrid = ShopandaAuditLogGrid\.mount\(\{\s+host: grid,\s+api: api,\s+query: new URLSearchParams\(location\.search\),/);
    assert.match(page, /if \(location\.pathname !== screenPath\) \{\s+return;\s+\}\s+routedURL = location\.pathname \+ qs;\s+history\.replaceState\(null, '', routedURL\);/);
    assert.match(page, /retention\.textContent = ShopandaAuditLogGrid\.retentionText\(meta\.retentionDays\);/);
    assert.match(page, /return navigator\.clipboard && navigator\.clipboard\.writeText \? navigator\.clipboard\.writeText\(text\) : null;/);
    assert.match(page, /downloadAuditExport\('csv', auditGrid\.exportURL\('csv'\)\);/);
    assert.match(page, /downloadAuditExport\('json', auditGrid\.exportURL\('json'\)\);/);
    assert.match(src, /function downloadAuditExport\(format, path\) \{\s+var url = API_BASE \+ path;/);
    assert.doesNotMatch(src, /\/admin\/audit\?offset=0&limit=50|No audit entries yet/);
});
