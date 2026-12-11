const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/admin_login.js");
    delete require.cache[resolved];
    return require(resolved);
}

function fakeFetch(responses) {
    const calls = [];
    const fn = (url, opts) => {
        calls.push({ url, body: JSON.parse(opts.body) });
        const next = responses.shift();
        return Promise.resolve({ status: next.status, json: () => Promise.resolve(next.body) });
    };
    fn.calls = calls;
    return fn;
}

test("password login returns the token", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 200, body: { data: { token: "jwt" } } }]);
    assert.deepEqual(await login.signIn(fetch, "/api/v1", "a@example.com", "pw"), { token: "jwt" });
    assert.equal(fetch.calls[0].url, "/api/v1/auth/login");
    assert.deepEqual(fetch.calls[0].body, { email: "a@example.com", password: "pw" });
});

test("mfa_required asks for a code instead of failing", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 200, body: { data: { mfa_required: true, pending_token: "pend" } } }]);
    assert.deepEqual(await login.signIn(fetch, "/api/v1", "a@example.com", "pw"), { pendingToken: "pend" });
});

test("wrong password shows the server message", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 401, body: { error: { message: "invalid credentials" } } }]);
    assert.deepEqual(await login.signIn(fetch, "/api/v1", "a@example.com", "bad"), { error: "invalid credentials" });
});

test("code step posts the pending token and trimmed code", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 200, body: { data: { token: "jwt" } } }]);
    assert.deepEqual(await login.verifyCode(fetch, "/api/v1", "pend", " 123456 "), { token: "jwt" });
    assert.equal(fetch.calls[0].url, "/api/v1/auth/login/mfa");
    assert.deepEqual(fetch.calls[0].body, { pending_token: "pend", code: "123456" });
});

test("wrong code keeps the challenge", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 401, body: { error: { message: "invalid authentication code" } } }]);
    assert.deepEqual(await login.verifyCode(fetch, "/api/v1", "pend", "000000"),
        { error: "invalid authentication code", expired: false });
});

test("expired challenge sends the user back to the password", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 401, body: { error: { message: "invalid or expired login challenge" } } }]);
    const out = await login.verifyCode(fetch, "/api/v1", "pend", "000000");
    assert.equal(out.expired, true);
});

test("locked account (429) stays on the code step with the server message", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 429, body: { error: { code: "rate_limited", message: "too many wrong codes, try again in a few minutes" } } }]);
    assert.deepEqual(await login.verifyCode(fetch, "/api/v1", "pend", "123456"),
        { error: "too many wrong codes, try again in a few minutes", expired: false, locked: true });
});

test("429 is never treated as an expired challenge", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 429, body: { error: { message: "invalid or expired login challenge" } } }]);
    const out = await login.verifyCode(fetch, "/api/v1", "pend", "123456");
    assert.equal(out.expired, false);
    assert.equal(out.locked, true);
});

test("busy guard runs one request at a time and disables the buttons meanwhile", async () => {
    const login = load();
    const button = { disabled: false };
    const run = login.busyGuard([button]);
    let finish;
    let starts = 0;
    const first = run(() => { starts++; return new Promise((resolve) => { finish = resolve; }); });
    assert.equal(button.disabled, true);
    assert.equal(run(() => { starts++; return Promise.resolve(); }), null);
    assert.equal(starts, 1);
    finish("ok");
    assert.equal(await first, "ok");
    assert.equal(button.disabled, false);
    await run(() => { starts++; return Promise.resolve(); });
    assert.equal(starts, 2);
});

test("busy guard frees the buttons after a failed request", async () => {
    const login = load();
    const button = { disabled: false };
    const run = login.busyGuard([button]);
    await assert.rejects(run(() => Promise.reject(new Error("network"))));
    assert.equal(button.disabled, false);
    await assert.rejects(run(() => { throw new Error("sync"); }));
    assert.equal(button.disabled, false);
});
