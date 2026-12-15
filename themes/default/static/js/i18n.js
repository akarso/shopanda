// Storefront script text in the page language (PR-2236). The layout prints
// the translations the theme's scripts use as
// <script type="application/json" id="i18n">{{ script_messages }}</script>:
// msgid → text, only for texts that have a translation. ShopandaI18n.t
// gives the translation, else the msgid, with {name} filled from an object
// of values. Load this file before the scripts that use it; each wraps it
// in its own function t and shows the msgid when the helper is missing.
(function (root, factory) {
    var api = factory();
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    if (root) {
        root.ShopandaI18n = api;
    }
})(typeof window !== "undefined" ? window : null, function () {
    var has = Object.prototype.hasOwnProperty;

    function read(doc) {
        var node = doc && doc.getElementById ? doc.getElementById("i18n") : null;
        if (!node) {
            return {};
        }
        try {
            var parsed = JSON.parse(node.textContent || "");
            return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : {};
        } catch (e) {
            return {};
        }
    }

    // fill replaces {name} in one pass, so a value with braces stays as is.
    function fill(text, values) {
        if (!values) {
            return text;
        }
        return text.replace(/\{([A-Za-z0-9_]+)\}/g, function (whole, name) {
            return has.call(values, name) ? String(values[name]) : whole;
        });
    }

    function translator(load) {
        var messages = null;
        return {
            t: function (msgid, values) {
                if (messages === null) {
                    messages = load();
                }
                var text = has.call(messages, msgid) && typeof messages[msgid] === "string" ? messages[msgid] : msgid;
                return fill(text, values);
            },
        };
    }

    var page = translator(function () {
        return read(typeof document !== "undefined" ? document : null);
    });

    return {
        t: page.t,
        // create reads doc instead of the page's document (tests, tools).
        create: function (doc) {
            return translator(function () {
                return read(doc);
            });
        },
    };
});
