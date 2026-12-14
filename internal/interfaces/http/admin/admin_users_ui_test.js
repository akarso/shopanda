const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const ui = require("./dist/admin_users_ui.js");

test("role cell offers customer next to the admin roles", () => {
    const html = ui.roleCellHTML({ id: "u1", email: "a@example.com", role: "manager" });
    for (const role of ["admin", "manager", "editor", "support", "customer"]) {
        assert.match(html, new RegExp('<option value="' + role + '"'));
    }
    assert.match(html, /<option value="manager" selected>/);
    assert.match(html, /class="admin-user-role" data-user-id="u1"/);
    assert.match(html, /aria-label="Role for a@example.com"/);
    assert.match(html, /<button type="button" class="admin-user-role-save" data-user-id="u1">Save role<\/button>/);
    assert.doesNotMatch(html, /onclick|onchange/);
});

test("role cell escapes user data", () => {
    const html = ui.roleCellHTML({ id: 'u"1', email: "<b>", role: "admin" });
    assert.match(html, /data-user-id="u&quot;1"/);
    assert.match(html, /aria-label="Role for &lt;b&gt;"/);
});

test("update body keeps name and status and sets the role", () => {
    const body = ui.updateBody({ first_name: "Ada", last_name: "L", status: "disabled", role: "admin" }, "customer");
    assert.deepEqual(body, { first_name: "Ada", last_name: "L", role: "customer", status: "disabled" });
    assert.equal(ui.updateBody({}, "editor").status, "active");
});

test("demotion to customer asks for confirmation, other roles do not", () => {
    assert.match(ui.confirmText({ email: "a@example.com" }, "customer"), /a@example\.com/);
    assert.match(ui.confirmText({ email: "a@example.com" }, "customer"), /signed out/);
    assert.equal(ui.confirmText({ email: "a@example.com" }, "editor"), "");
});

function fakeGrid() {
    const listeners = {};
    return {
        listeners,
        addEventListener(type, fn) { listeners[type] = fn; },
        querySelector(sel) { return this.selects[sel] || null; },
        selects: {}
    };
}

test("save sends PUT for the changed role and reports success", async () => {
    const grid = fakeGrid();
    grid.selects['select.admin-user-role[data-user-id="u2"]'] = { value: "customer" };
    const calls = [];
    let done = 0;
    ui.wire(grid, [{ id: "u2", email: "b@example.com", role: "manager", status: "active", first_name: "B", last_name: "" }], {
        api: (url, opts) => { calls.push([url, opts]); return Promise.resolve({ data: { user: {} } }); },
        confirm: () => true,
        onDone: () => { done++; },
        onError: (msg) => { throw new Error(msg); }
    });
    const btn = { getAttribute: () => "u2", closest: () => btn };
    await grid.listeners.click({ target: btn });
    assert.equal(calls.length, 1);
    assert.equal(calls[0][0], "/admin/users/u2");
    assert.equal(calls[0][1].method, "PUT");
    assert.deepEqual(JSON.parse(calls[0][1].body), { first_name: "B", last_name: "", role: "customer", status: "active" });
    assert.equal(done, 1);
});

test("declined confirmation and unchanged role send nothing; API error is shown", async () => {
    const grid = fakeGrid();
    const select = { value: "customer" };
    grid.selects['select.admin-user-role[data-user-id="u2"]'] = select;
    const calls = [];
    const errors = [];
    let confirmAnswer = false;
    ui.wire(grid, [{ id: "u2", email: "b@example.com", role: "manager", status: "active" }], {
        api: (url, opts) => { calls.push(url); return Promise.resolve({ error: { message: "cannot change your own role" } }); },
        confirm: () => Promise.resolve(confirmAnswer),
        onDone: () => {},
        onError: (msg) => errors.push(msg)
    });
    const btn = { getAttribute: () => "u2", closest: () => btn };
    await grid.listeners.click({ target: btn });
    assert.equal(calls.length, 0);

    select.value = "manager";
    await grid.listeners.click({ target: btn });
    assert.equal(calls.length, 0);

    select.value = "customer";
    confirmAnswer = true;
    await grid.listeners.click({ target: btn });
    assert.equal(calls.length, 1);
    assert.deepEqual(errors, ["cannot change your own role"]);
});

function pagedUsers(total) {
    const all = [];
    for (let i = 0; i < total; i++) {
        all.push({ id: "u" + i, email: "u" + i + "@example.com", role: "editor" });
    }
    const calls = [];
    const api = (url) => {
        calls.push(url);
        const q = new URL(url, "http://x").searchParams;
        const offset = Number(q.get("offset"));
        const limit = Number(q.get("limit"));
        return Promise.resolve({ data: { users: all.slice(offset, offset + limit), offset, limit } });
    };
    return { api, calls };
}

test("loadAll reads every admin user page from /admin/users", async () => {
    const { api, calls } = pagedUsers(230);
    const got = await ui.loadAll(api);
    assert.equal(got.error, undefined);
    assert.equal(got.users.length, 230);
    assert.equal(got.users[229].id, "u229");
    assert.deepEqual(calls, [
        "/admin/users?offset=0&limit=100",
        "/admin/users?offset=100&limit=100",
        "/admin/users?offset=200&limit=100"
    ]);
});

test("loadAll stops after an exactly full last page", async () => {
    const { api, calls } = pagedUsers(100);
    const got = await ui.loadAll(api);
    assert.equal(got.users.length, 100);
    assert.equal(calls.length, 2);
});

test("loadAll returns the API error and no users", async () => {
    let n = 0;
    const api = () => {
        n++;
        if (n === 1) {
            return Promise.resolve({ data: { users: new Array(100).fill({ id: "x" }) } });
        }
        return Promise.resolve({ error: { code: "forbidden", message: "no" } });
    };
    const got = await ui.loadAll(api);
    assert.deepEqual(got.error, { code: "forbidden", message: "no" });
    assert.equal(got.users, undefined);

    const malformed = await ui.loadAll(() => Promise.resolve({ data: {} }));
    assert.equal(malformed.error.message, "Failed to load users and roles.");
});

test("index.html loads the module before admin.js", () => {
    const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
    const uiPos = index.indexOf('src="/admin/admin_users_ui.js"');
    const adminPos = index.indexOf('src="/admin/admin.js"');
    assert.ok(uiPos > 0, "admin_users_ui.js script tag missing");
    assert.ok(uiPos < adminPos, "admin_users_ui.js must load before admin.js");
});
