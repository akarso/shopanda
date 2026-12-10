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

test("expired or locked challenge sends the user back to the password", async () => {
    const login = load();
    const fetch = fakeFetch([{ status: 401, body: { error: { message: "invalid or expired login challenge" } } }]);
    const out = await login.verifyCode(fetch, "/api/v1", "pend", "000000");
    assert.equal(out.expired, true);
});
