(function (factory) {
    var api = factory();
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    if (typeof document !== "undefined") {
        api.bind(document, window);
    }
})(function () {
    // t is the page's text for msgid (i18n.js, PR-2236), else the msgid.
    function t(msgid, values) {
        return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
    }
    var utility = "details.account-widget[open], details.cart-widget__details[open], details.site-category-menu[open], details.listing-sort[open]";

    function refreshMiniCart(shell, win) {
        if (!shell) {
            return false;
        }
        var url = shell.getAttribute("hx-get");
        if (!url || !win.htmx || typeof win.htmx.ajax !== "function") {
            return false;
        }
        win.htmx.ajax("GET", url, { source: shell, target: shell, swap: "innerHTML" });
        return true;
    }

    function refreshOpenMiniCarts(root, win) {
        var shells = root.querySelectorAll(".mini-cart-shell");
        var refreshed = 0;
        for (var i = 0; i < shells.length; i++) {
            var details = shells[i].closest("details");
            if (details && !details.open) {
                continue;
            }
            if (refreshMiniCart(shells[i], win)) {
                refreshed++;
            }
        }
        return refreshed;
    }

    function bind(doc, win) {
        var nav = doc.querySelector(".site-nav-disclosure");
        var wide = win.matchMedia("(min-width: 641px)");

        function syncNav() {
            if (!nav) {
                return;
            }
            if (wide.matches) {
                nav.setAttribute("open", "");
                return;
            }
            nav.removeAttribute("open");
        }

        syncNav();
        if (typeof wide.addEventListener === "function") {
            wide.addEventListener("change", syncNav);
        } else if (typeof wide.addListener === "function") {
            wide.addListener(syncNav);
        }

        // Listing filters: a column from 900px, a closed disclosure below.
        var filters = doc.querySelector(".listing-filters-disclosure");
        var filtersWide = win.matchMedia("(min-width: 900px)");

        function syncFilters() {
            if (!filters) {
                return;
            }
            if (filtersWide.matches) {
                filters.setAttribute("open", "");
                return;
            }
            filters.removeAttribute("open");
        }

        syncFilters();
        if (typeof filtersWide.addEventListener === "function") {
            filtersWide.addEventListener("change", syncFilters);
        } else if (typeof filtersWide.addListener === "function") {
            filtersWide.addListener(syncFilters);
        }

        doc.addEventListener("toggle", function (event) {
            var details = event.target;
            if (!details || details.tagName !== "DETAILS" || !details.open) {
                return;
            }
            if (!details.classList.contains("account-widget") && !details.classList.contains("cart-widget__details") &&
                !details.classList.contains("site-category-menu") && !details.classList.contains("listing-sort")) {
                return;
            }
            var open = doc.querySelectorAll(utility);
            for (var i = 0; i < open.length; i++) {
                if (open[i] !== details) {
                    open[i].removeAttribute("open");
                }
            }
        }, true);

        doc.addEventListener("pointerdown", function (event) {
            var open = doc.querySelectorAll(utility);
            for (var i = 0; i < open.length; i++) {
                if (!open[i].contains(event.target)) {
                    open[i].removeAttribute("open");
                }
            }
        });

        doc.addEventListener("keydown", function (event) {
            if (event.key !== "Escape") {
                return;
            }
            var open = doc.querySelectorAll(utility);
            if (open.length === 0) {
                return;
            }
            var inside = false;
            for (var i = 0; i < open.length; i++) {
                if (open[i].contains(event.target)) {
                    inside = true;
                }
                open[i].removeAttribute("open");
            }
            if (inside) {
                event.preventDefault();
            }
        });

        doc.body.addEventListener("cart-updated", function () {
            refreshOpenMiniCarts(doc, win);
        });

        bindTouchSubmenus(doc, win);
        bindScheme(doc, win);
    }

    // Header submenus on touch tablets (PR-2122): from 641px a submenu opens
    // on hover, which a tap never gives. The first tap on a top-level parent
    // opens its submenu; a second tap follows the link. Deeper levels are
    // already shown inside the open panel, so only top-level items count.
    var SUBMENU_OPEN = "is-submenu-open";

    function topLevelParent(nav, link) {
        var li = link && link.parentNode;
        if (!li || li.tagName !== "LI" || !li.parentNode || li.parentNode.parentNode !== nav) {
            return null;
        }
        for (var i = 0; i < li.children.length; i++) {
            if (li.children[i].tagName === "UL") {
                return li;
            }
        }
        return null;
    }

    function bindTouchSubmenus(doc, win) {
        var nav = doc.querySelector(".site-nav");
        if (!nav) {
            return;
        }
        var wide = win.matchMedia("(min-width: 641px)");
        var pointer = "";
        var openItem = null;
        var openLink = null;

        function close() {
            if (!openItem) {
                return;
            }
            openItem.classList.remove(SUBMENU_OPEN);
            openLink.removeAttribute("aria-expanded");
            openItem = null;
            openLink = null;
        }

        doc.addEventListener("pointerdown", function (event) {
            pointer = event.pointerType || "";
            if (openItem && !openItem.contains(event.target)) {
                close();
            }
        }, true);

        doc.addEventListener("keydown", function (event) {
            pointer = "";
            if (event.key === "Escape") {
                close();
            }
        }, true);

        nav.addEventListener("click", function (event) {
            if (!wide.matches || (pointer !== "touch" && pointer !== "pen")) {
                return;
            }
            var link = event.target && event.target.closest ? event.target.closest("a") : null;
            var li = topLevelParent(nav, link);
            if (!li || li === openItem) {
                return;
            }
            event.preventDefault();
            close();
            li.classList.add(SUBMENU_OPEN);
            link.setAttribute("aria-expanded", "true");
            openItem = li;
            openLink = link;
        });

        if (typeof wide.addEventListener === "function") {
            wide.addEventListener("change", close);
        } else if (typeof wide.addListener === "function") {
            wide.addListener(close);
        }
    }

    // Color scheme (PR-1326): system → light → dark → system. The choice lives
    // in localStorage under "shopanda-theme"; layout.html applies it before
    // the stylesheet so the page does not flash. Pages stay cacheable because
    // the server never sees the choice.
    var SCHEME_KEY = "shopanda-theme";

    function nextScheme(mode) {
        if (mode === "light") {
            return "dark";
        }
        if (mode === "dark") {
            return "system";
        }
        return "light";
    }

    // schemeWords is the toggle's label and title for mode, one whole
    // sentence per mode so a translation can word each its own way.
    function schemeWords(mode) {
        if (mode === "light") {
            return { label: t("Color scheme: light. Switch to dark."), title: t("Color scheme: light") };
        }
        if (mode === "dark") {
            return { label: t("Color scheme: dark. Switch to system."), title: t("Color scheme: dark") };
        }
        return { label: t("Color scheme: system. Switch to light."), title: t("Color scheme: system") };
    }

    function readScheme(win) {
        try {
            var stored = win.localStorage ? win.localStorage.getItem(SCHEME_KEY) : null;
            return stored === "light" || stored === "dark" ? stored : "system";
        } catch (e) {
            return "system";
        }
    }

    function writeScheme(win, mode) {
        try {
            if (!win.localStorage) {
                return;
            }
            if (mode === "system") {
                win.localStorage.removeItem(SCHEME_KEY);
            } else {
                win.localStorage.setItem(SCHEME_KEY, mode);
            }
        } catch (e) {
            // Blocked storage: the choice lasts for this page only.
        }
    }

    function paintScheme(doc, button, mode) {
        var root = doc.documentElement;
        if (mode === "system") {
            root.removeAttribute("data-theme");
        } else {
            root.setAttribute("data-theme", mode);
        }
        if (button) {
            var words = schemeWords(mode);
            button.setAttribute("aria-label", words.label);
            button.setAttribute("title", words.title);
        }
    }

    function bindScheme(doc, win) {
        var button = doc.querySelector("[data-scheme-toggle]");
        if (!button || !doc.documentElement) {
            return;
        }
        var mode = readScheme(win);
        paintScheme(doc, button, mode);
        button.removeAttribute("hidden");
        button.addEventListener("click", function () {
            mode = nextScheme(mode);
            writeScheme(win, mode);
            paintScheme(doc, button, mode);
        });
    }

    return { bind: bind, bindScheme: bindScheme, bindTouchSubmenus: bindTouchSubmenus, nextScheme: nextScheme, refreshMiniCart: refreshMiniCart };
});
