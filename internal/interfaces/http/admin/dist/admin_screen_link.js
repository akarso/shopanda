// admin_screen_link.js — links from admin hints to other admin screens
// (PR-1906b). The label is the sidebar's ("Catalog → Attributes"), so a hint
// always uses the words of the menu. Plain text instead of a link when the
// sidebar hides that screen or the signed-in user lacks the permission the
// screen needs, so a hint never leads to a "no access" page.
// Loaded before admin.js; also CommonJS-exported for Node tests.
(function (root) {
    "use strict";

    // Permission each linkable screen needs to load (the API it reads first).
    // A screen without an entry is linked whenever the sidebar shows it.
    var PERMISSIONS = {
        "/admin/products": "products.read",
        "/admin/catalog/categories": "categories.read",
        "/admin/catalog/attributes": "categories.read",
        "/admin/content/email-templates": "content.read",
        "/admin/operations/shipping": "shipping.read",
        "/admin/operations/payments": "settings.read",
        "/admin/appearance/site-identity": "settings.read",
        "/admin/settings": "settings.read",
        "/admin/settings/tax": "settings.read",
        "/admin/settings/store-information": "settings.read",
        "/admin/settings/store-addresses": "settings.read",
        "/admin/settings/inventory": "settings.read",
        "/admin/settings/localization": "settings.read"
    };

    var config = { can: null, nav: null };

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function text(el) {
        return el ? String(el.textContent || "").replace(/\s+/g, " ").trim() : "";
    }

    function isHidden(el) {
        for (var n = el; n && n.getAttribute; n = n.parentElement) {
            if (n.hidden || (n.style && n.style.display === "none")) {
                return true;
            }
        }
        return false;
    }

    // screensFromNav reads {path: {label, hidden}} from the sidebar nav:
    // "Group → Entry", or the entry alone outside a group (Dashboard).
    function screensFromNav(nav) {
        var out = {};
        if (!nav || !nav.querySelectorAll) {
            return out;
        }
        var links = nav.querySelectorAll("a[data-link]");
        for (var i = 0; i < links.length; i++) {
            var a = links[i];
            var label = text(a.querySelector(".nav-label")) || text(a);
            var group = a.closest ? a.closest(".nav-group") : null;
            var groupLabel = group ? text(group.querySelector(".nav-group-label")) : "";
            out[a.getAttribute("href")] = {
                label: groupLabel ? groupLabel + " → " + label : label,
                hidden: isHidden(a)
            };
        }
        return out;
    }

    function currentNav() {
        if (config.nav) {
            return config.nav;
        }
        var doc = root.document;
        return doc && doc.querySelector ? doc.querySelector(".admin-sidebar nav") : null;
    }

    // configure sets can(permission) → bool (the signed-in user's rights) and,
    // for tests, the nav element.
    function configure(opts) {
        opts = opts || {};
        if ("can" in opts) {
            config.can = opts.can;
        }
        if ("nav" in opts) {
            config.nav = opts.nav;
        }
    }

    // html renders the reference to the screen at path. opts: suffix (text
    // after the label, e.g. " → Email" for a section), fragment (id on the
    // target page), subpath (a page below the screen, e.g. "/back_in_stock"),
    // screens and can (override the configured ones). Throws for a path the
    // sidebar does not have.
    function html(path, opts) {
        opts = opts || {};
        var screens = opts.screens || screensFromNav(currentNav());
        var screen = screens[path];
        if (!screen) {
            throw new Error("admin_screen_link: no sidebar entry for " + path);
        }
        var label = screen.label + (opts.suffix || "");
        var can = opts.can || config.can;
        var perm = PERMISSIONS[path];
        if (screen.hidden || (perm && typeof can === "function" && !can(perm))) {
            return esc(label);
        }
        var href = path + (opts.subpath || "") + (opts.fragment ? "#" + opts.fragment : "");
        return '<a href="' + esc(href) + '" data-link>' + esc(label) + "</a>";
    }

    // scrollToHash brings the element named by hash ("#id") into view once it
    // exists: screens render their sections after their data loads, so it
    // retries for a short while. Returns a cancel function.
    function scrollToHash(doc, hash, opts) {
        opts = opts || {};
        var id = String(hash || "").replace(/^#/, "");
        var tries = opts.tries || 40;
        var delay = opts.delay || 50;
        var timer = null;
        var cancelled = false;
        if (!id || !doc || !doc.getElementById) {
            return function () {};
        }
        function attempt() {
            if (cancelled) {
                return;
            }
            var el = doc.getElementById(id);
            if (el) {
                if (el.scrollIntoView) {
                    el.scrollIntoView({ block: "start" });
                }
                return;
            }
            tries--;
            if (tries > 0) {
                timer = setTimeout(attempt, delay);
            }
        }
        attempt();
        return function () {
            cancelled = true;
            if (timer) {
                clearTimeout(timer);
            }
        };
    }

    var api = {
        PERMISSIONS: PERMISSIONS,
        screensFromNav: screensFromNav,
        configure: configure,
        html: html,
        scrollToHash: scrollToHash
    };
    root.ShopandaAdminScreenLink = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
