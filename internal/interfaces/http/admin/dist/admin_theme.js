// Admin color scheme and the skip-link focus handoff.
// ShopandaAdminThemeBoot and ShopandaAdminThemeColor live once, in the head.
// This file is the classic script immediately after the header.
(function (root) {
    var STORAGE_KEY = "shopanda-admin-theme";
    var memoryStored = null;
    var storageBlocked = false;

    function resolveAdminTheme(stored, systemDark) {
        if (typeof root.ShopandaAdminThemeBoot !== "function") {
            throw new Error("ShopandaAdminThemeBoot missing");
        }
        return root.ShopandaAdminThemeBoot(stored, !!systemDark);
    }

    function themeColor(theme) {
        var colors = root.ShopandaAdminThemeColor;
        if (!colors || !colors[theme]) {
            throw new Error("ShopandaAdminThemeColor missing");
        }
        return colors[theme];
    }

    function schemeMode(stored) {
        if (stored === "dark" || stored === "light") {
            return stored;
        }
        return "system";
    }

    function nextSchemeMode(mode) {
        if (mode === "light") return "dark";
        if (mode === "dark") return "system";
        return "light";
    }

    function readStoredTheme() {
        if (storageBlocked) {
            return memoryStored;
        }
        try {
            if (!root.localStorage || typeof root.localStorage.getItem !== "function") {
                return memoryStored;
            }
            return root.localStorage.getItem(STORAGE_KEY);
        } catch (e) {
            storageBlocked = true;
            return memoryStored;
        }
    }

    function writeStoredTheme(value) {
        memoryStored = value;
        try {
            if (!root.localStorage) {
                storageBlocked = true;
                return;
            }
            if (value == null) {
                if (typeof root.localStorage.removeItem === "function") {
                    root.localStorage.removeItem(STORAGE_KEY);
                }
                return;
            }
            if (typeof root.localStorage.setItem === "function") {
                root.localStorage.setItem(STORAGE_KEY, value);
            }
        } catch (e) {
            storageBlocked = true;
        }
    }

    function systemDark() {
        if (!root.matchMedia) {
            return false;
        }
        var mq = root.matchMedia("(prefers-color-scheme: dark)");
        return !!(mq && mq.matches);
    }

    function paintScheme(mode) {
        var doc = root.document;
        if (!doc || !doc.documentElement) {
            return;
        }
        var resolved = resolveAdminTheme(mode === "system" ? null : mode, systemDark());
        doc.documentElement.setAttribute("data-theme", resolved);
        var meta = typeof doc.querySelector === "function" ? doc.querySelector('meta[name="theme-color"]') : null;
        if (meta && typeof meta.setAttribute === "function") {
            meta.setAttribute("content", themeColor(resolved));
        }
        var btn = typeof doc.getElementById === "function" ? doc.getElementById("admin-theme-toggle") : null;
        var valueEl = typeof doc.getElementById === "function" ? doc.getElementById("admin-theme-value") : null;
        var label = mode === "dark" ? "Dark" : mode === "light" ? "Light" : "System";
        if (valueEl) {
            valueEl.textContent = label;
        } else if (btn) {
            btn.textContent = label;
        }
        if (btn && typeof btn.removeAttribute === "function") {
            btn.removeAttribute("aria-pressed");
            btn.removeAttribute("aria-label");
        }
    }

    function syncAdminTheme() {
        paintScheme(schemeMode(readStoredTheme()));
    }

    function toggleAdminTheme() {
        var mode = schemeMode(readStoredTheme());
        var next = nextSchemeMode(mode);
        writeStoredTheme(next === "system" ? null : next);
        paintScheme(next);
    }

    function bindAdminThemeToggle() {
        var doc = root.document;
        var btn = doc && typeof doc.getElementById === "function" ? doc.getElementById("admin-theme-toggle") : null;
        if (!btn || btn.getAttribute("data-bound")) {
            syncAdminTheme();
            return;
        }
        btn.setAttribute("data-bound", "1");
        btn.addEventListener("click", toggleAdminTheme);
        syncAdminTheme();
    }

    function onSchemeChange() {
        var stored = readStoredTheme();
        if (stored === "dark" || stored === "light") {
            return;
        }
        syncAdminTheme();
    }

    function bindSystemScheme() {
        if (!root.matchMedia) {
            return;
        }
        var mq = root.matchMedia("(prefers-color-scheme: dark)");
        if (!mq) {
            return;
        }
        if (typeof mq.addEventListener === "function") {
            mq.addEventListener("change", onSchemeChange);
            return;
        }
        if (typeof mq.addListener === "function") {
            mq.addListener(onSchemeChange);
        }
    }

    function bindStorageSync() {
        if (typeof root.addEventListener !== "function") {
            return;
        }
        root.addEventListener("storage", function (event) {
            if (!event || event.key !== STORAGE_KEY) {
                return;
            }
            syncAdminTheme();
        });
    }

    function activateSkipLink(event, doc) {
        doc = doc || root.document;
        var target = doc && typeof doc.getElementById === "function" ? doc.getElementById("admin-content") : null;
        if (!target || typeof target.focus !== "function") {
            return false;
        }
        if (event && typeof event.preventDefault === "function") {
            event.preventDefault();
        }
        target.focus();
        return true;
    }

    function bindAdminSkipLink() {
        var doc = root.document;
        var skip = doc && typeof doc.querySelector === "function" ? doc.querySelector(".admin-skip") : null;
        if (!skip || skip.getAttribute("data-bound")) {
            return;
        }
        skip.setAttribute("data-bound", "1");
        function onActivate(event) {
            if (event && event.type === "keydown" && event.key !== "Enter" && event.key !== " " && event.key !== "Spacebar") {
                return;
            }
            activateSkipLink(event, doc);
        }
        skip.addEventListener("click", onActivate);
        skip.addEventListener("keydown", onActivate);
    }

    var api = {
        STORAGE_KEY: STORAGE_KEY,
        resolveAdminTheme: resolveAdminTheme,
        schemeMode: schemeMode,
        nextSchemeMode: nextSchemeMode,
        syncAdminTheme: syncAdminTheme,
        toggleAdminTheme: toggleAdminTheme,
        bindAdminThemeToggle: bindAdminThemeToggle,
        bindAdminSkipLink: bindAdminSkipLink,
        activateSkipLink: activateSkipLink,
        bootAdminTheme: function () {
            syncAdminTheme();
            bindAdminThemeToggle();
            bindAdminSkipLink();
            bindSystemScheme();
            bindStorageSync();
        }
    };

    root.ShopandaAdminTheme = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    } else {
        api.bootAdminTheme();
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
