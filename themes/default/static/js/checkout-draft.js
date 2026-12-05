// Remembers guest checkout fields in this tab. "Edit address" and "Start over"
// are new page loads, so the server does not have what the shopper just typed.
(function () {
    var KEY = "shopanda-checkout-draft";
    var FIELDS = [
        "contact_email",
        "first_name",
        "last_name",
        "street",
        "city",
        "postcode",
        "country",
        "shipping_method",
        "payment_method"
    ];

    function read() {
        try {
            var raw = sessionStorage.getItem(KEY);
            if (!raw) {
                return {};
            }
            var parsed = JSON.parse(raw);
            return parsed && typeof parsed === "object" ? parsed : {};
        } catch (e) {
            return {};
        }
    }

    function write(draft) {
        try {
            sessionStorage.setItem(KEY, JSON.stringify(draft));
        } catch (e) {
            /* private mode or a full store: checkout still works */
        }
    }

    function clear() {
        try {
            sessionStorage.removeItem(KEY);
        } catch (e) {
            /* ignore */
        }
    }

    if (document.querySelector("[data-checkout-complete]")) {
        clear();
        return;
    }

    function named(form, name) {
        var list = form.elements[name];
        if (!list) {
            return [];
        }
        if (typeof list.length === "number" && !list.tagName) {
            return Array.prototype.slice.call(list);
        }
        return [list];
    }

    function apply(form, draft) {
        FIELDS.forEach(function (name) {
            var value = draft[name];
            if (!value) {
                return;
            }
            var fields = named(form, name);
            if (!fields.length) {
                return;
            }
            if (fields[0].type === "radio") {
                for (var i = 0; i < fields.length; i++) {
                    fields[i].checked = fields[i].value === value;
                }
                return;
            }
            fields[0].value = value;
        });
    }

    function capture(form, draft) {
        FIELDS.forEach(function (name) {
            var fields = named(form, name);
            if (!fields.length) {
                return;
            }
            if (fields[0].type === "radio") {
                for (var i = 0; i < fields.length; i++) {
                    if (fields[i].checked) {
                        draft[name] = fields[i].value;
                    }
                }
                return;
            }
            if (fields[0].value) {
                draft[name] = fields[0].value;
            }
        });
    }

    var forms = document.querySelectorAll("form.checkout-form");
    if (!forms.length) {
        return;
    }
    var draft = read();
    for (var i = 0; i < forms.length; i++) {
        apply(forms[i], draft);
        capture(forms[i], draft);
        forms[i].addEventListener("input", function () {
            capture(this, draft);
            write(draft);
        });
        forms[i].addEventListener("change", function () {
            capture(this, draft);
            write(draft);
        });
        forms[i].addEventListener("submit", function () {
            capture(this, draft);
            write(draft);
        });
    }
    write(draft);
})();
