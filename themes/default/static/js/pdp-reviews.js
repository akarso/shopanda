// Product review form (PR-1334; was inline in _product_details.html).
// Posts JSON with the CSRF token from /storefront/csrf and reports the result
// in [data-review-status].
(function () {
    // t is the page's text for msgid (i18n.js, PR-2236), else the msgid.
    function t(msgid, values) {
        return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
    }
    // showStatus fills the status line and says what kind of message it is
    // (PR-1907: success is green, error is red).
    function showStatus(status, kind, text) {
        if (!status) { return; }
        status.textContent = text;
        status.setAttribute("data-kind", kind);
    }
    var form = document.querySelector("[data-review-form]");
    if (!form) { return; }
    form.addEventListener("submit", function (event) {
        event.preventDefault();
        var status = form.querySelector("[data-review-status]");
        var payload = {
            rating: Number(form.elements.rating.value),
            title: form.elements.title.value,
            body: form.elements.body.value
        };
        fetch("/storefront/csrf", { credentials: "same-origin" }).then(function (res) {
            return res.json();
        }).then(function (body) {
            var token = body && body.data && body.data.csrf_token;
            return fetch(form.action, {
                method: "POST",
                credentials: "same-origin",
                headers: {
                    "Content-Type": "application/json",
                    "X-CSRF-Token": token || ""
                },
                body: JSON.stringify(payload)
            });
        }).then(function (res) {
            if (!res) { return; }
            if (res.ok) {
                form.reset();
                showStatus(status, "success", t("Submitted. It appears here after it is approved."));
                return;
            }
            return res.json().then(function (body) {
                var message = body && body.error && body.error.message;
                showStatus(status, "error", message || t("The review could not be submitted."));
            });
        }).catch(function () {
            showStatus(status, "error", t("The review could not be submitted."));
        });
    });
})();
