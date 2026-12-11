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
    // {error, expired}; expired means the challenge is gone (timed out) and
    // the user must sign in with the password again. A locked account (too
    // many wrong codes, HTTP 429) resolves to {error, expired: false,
    // locked: true}: the user stays on the code step and waits (PR-1995).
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
            if (result.status === 429) {
                return { error: message, expired: false, locked: true };
            }
            return { error: message, expired: message === EXPIRED_CHALLENGE };
        });
    }

    // busyGuard returns run(start) for a submit handler: start() runs only
    // when no earlier run is still going, and the buttons stay disabled until
    // its promise settles. run returns that promise, or null when skipped
    // (PR-1995: no double submit).
    function busyGuard(buttons) {
        var busy = false;
        function setDisabled(on) {
            for (var i = 0; i < buttons.length; i++) {
                if (buttons[i]) {
                    buttons[i].disabled = on;
                }
            }
        }
        return function run(start) {
            if (busy) {
                return null;
            }
            busy = true;
            setDisabled(true);
            function done() {
                busy = false;
                setDisabled(false);
            }
            var pending;
            try {
                pending = Promise.resolve(start());
            } catch (err) {
                pending = Promise.reject(err);
            }
            return pending.then(function (value) {
                done();
                return value;
            }, function (err) {
                done();
                throw err;
            });
        };
    }

    var api = { signIn: signIn, verifyCode: verifyCode, busyGuard: busyGuard };
    root.ShopandaAdminLogin = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
