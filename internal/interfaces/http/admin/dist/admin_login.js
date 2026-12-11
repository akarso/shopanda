// Admin sign-in requests: password, then the MFA code when the server asks
// for one (PR-1931). Loaded before admin.js; no DOM access here.
(function (root) {
    var EXPIRED_CHALLENGE = "invalid or expired login challenge";

    function postJSON(fetchFn, url, payload) {
        return fetchFn(url, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload)
        }).then(function (res) {
            return res.json().then(function (body) {
                return { status: res.status, body: body || {} };
            });
        });
    }

    function errorMessage(body, fallback) {
        return (body && body.error && body.error.message) || fallback;
    }

    // signIn posts the password. Resolves to {token}, {pendingToken} when an
    // MFA code is needed, or {error}. Rejects on a network failure.
    function signIn(fetchFn, apiBase, email, password) {
        return postJSON(fetchFn, apiBase + "/auth/login", { email: email, password: password })
            .then(function (result) {
                var data = result.body.data;
                if (result.status === 200 && data && data.token) {
                    return { token: data.token };
                }
                if (result.status === 200 && data && data.mfa_required && data.pending_token) {
                    return { pendingToken: data.pending_token };
                }
                return { error: errorMessage(result.body, "Login failed") };
            });
    }

    // verifyCode posts the TOTP or recovery code. Resolves to {token} or
    // {error, expired}; expired means the challenge is gone (timed out or too
    // many wrong codes) and the user must sign in with the password again.
    function verifyCode(fetchFn, apiBase, pendingToken, code) {
        return postJSON(fetchFn, apiBase + "/auth/login/mfa", {
            pending_token: pendingToken,
            code: String(code == null ? "" : code).trim()
        }).then(function (result) {
            var data = result.body.data;
            if (result.status === 200 && data && data.token) {
                return { token: data.token };
            }
            var message = errorMessage(result.body, "Invalid authentication code");
            return { error: message, expired: message === EXPIRED_CHALLENGE };
        });
    }

    var api = { signIn: signIn, verifyCode: verifyCode };
    root.ShopandaAdminLogin = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
