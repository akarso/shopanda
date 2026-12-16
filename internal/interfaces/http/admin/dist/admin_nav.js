// Admin shell navigation (D11/D12, PR-1317): sidebar rail, collapsible
// groups, rail tooltips, and the store / language / currency scope popover.
// The phone drawer (data-nav) stays in admin.js; this file only sets
// data-sidebar to "drawer" there so the rail rules do not apply.
(function (root) {
    var MODE_KEY = "shopanda-admin-nav";
    var GROUPS_KEY = "shopanda-admin-nav-groups";
    var DRAWER_MAX_WIDTH = 640;
    var RAIL_MAX_WIDTH = 1023;

    // resolveSidebarMode returns "drawer", "rail", or "expanded".
    function resolveSidebarMode(stored, width) {
        if (width <= DRAWER_MAX_WIDTH) {
            return "drawer";
        }
        if (stored === "rail" || stored === "expanded") {
            return stored;
        }
        return width <= RAIL_MAX_WIDTH ? "rail" : "expanded";
    }

    // resolveOpenGroups keeps the stored groups that still exist and adds the
    // group holding the current page.
    function resolveOpenGroups(stored, currentGroup, allGroups) {
        var open = [];
        var list = Array.isArray(stored) ? stored : [];
        for (var i = 0; i < list.length; i++) {
            if (allGroups.indexOf(list[i]) >= 0 && open.indexOf(list[i]) < 0) {
                open.push(list[i]);
            }
        }
        if (currentGroup && allGroups.indexOf(currentGroup) >= 0 && open.indexOf(currentGroup) < 0) {
            open.push(currentGroup);
        }
        return open;
    }

    function toggleGroup(open, id) {
        var next = open.slice();
        var at = next.indexOf(id);
        if (at >= 0) {
            next.splice(at, 1);
        } else {
            next.push(id);
        }
        return next;
    }

    function parseStoredGroups(raw) {
        if (raw == null) {
            return null;
        }
        try {
            var parsed = JSON.parse(raw);
            if (!Array.isArray(parsed)) {
                return null;
            }
            return parsed.filter(function (v) { return typeof v === "string"; });
        } catch (e) {
            return null;
        }
    }

    function scopeSummary(store, language, currency) {
        var parts = [store, language, currency].filter(function (v) { return !!v; });
        return parts.length ? parts.join(" · ") : "Scope";
    }

    function storageGet(key) {
        try {
            return root.localStorage ? root.localStorage.getItem(key) : null;
        } catch (e) {
            return null;
        }
    }

    function storageSet(key, value) {
        try {
            if (root.localStorage) {
                root.localStorage.setItem(key, value);
            }
        } catch (e) {
            // Private mode or blocked storage: the choice lasts for this page only.
        }
    }

    function byId(id) {
        return root.document.getElementById(id);
    }

    function viewportWidth() {
        return root.innerWidth || root.document.documentElement.clientWidth;
    }

    function applySidebarMode() {
        var layout = byId("admin-layout");
        if (!layout) return;
        var mode = resolveSidebarMode(storageGet(MODE_KEY), viewportWidth());
        layout.setAttribute("data-sidebar", mode);
        var button = byId("admin-nav-collapse");
        if (button) {
            var expanded = mode !== "rail";
            button.setAttribute("aria-expanded", expanded ? "true" : "false");
            var label = button.querySelector(".nav-label");
            if (label) label.textContent = expanded ? "Collapse menu" : "Expand menu";
            var use = button.querySelector("use");
            if (use) use.setAttribute("href", expanded ? "/admin/icons.svg#panel-left-close" : "/admin/icons.svg#panel-left-open");
        }
        if (mode !== "rail") hideTip();
    }

    function toggleSidebar() {
        var layout = byId("admin-layout");
        if (!layout) return;
        storageSet(MODE_KEY, layout.getAttribute("data-sidebar") === "rail" ? "expanded" : "rail");
        applySidebarMode();
    }

    function groupSections() {
        return Array.prototype.slice.call(root.document.querySelectorAll(".nav-group[data-nav-group]"));
    }

    function groupIds() {
        return groupSections().map(function (s) { return s.getAttribute("data-nav-group"); });
    }

    function openGroupIds() {
        return groupSections().filter(function (s) {
            return !s.hasAttribute("data-collapsed");
        }).map(function (s) { return s.getAttribute("data-nav-group"); });
    }

    function currentGroupId() {
        var link = root.document.querySelector('.admin-sidebar a[aria-current="page"]');
        var section = link && link.closest(".nav-group[data-nav-group]");
        return section ? section.getAttribute("data-nav-group") : "";
    }

    function paintGroups(open) {
        groupSections().forEach(function (section) {
            var isOpen = open.indexOf(section.getAttribute("data-nav-group")) >= 0;
            if (isOpen) section.removeAttribute("data-collapsed");
            else section.setAttribute("data-collapsed", "");
            var toggle = section.querySelector(".nav-group-toggle");
            if (toggle) toggle.setAttribute("aria-expanded", isOpen ? "true" : "false");
        });
    }

    // currentNavHref picks the one sidebar link for path (PR-1906f): of the
    // hrefs that equal path or are a prefix of it at a "/" boundary, the
    // longest. "/admin/store/currencies" → Currencies, not Stores too;
    // "/admin/products/123" → Products. "" when none matches.
    function currentNavHref(hrefs, path) {
        var best = "";
        path = String(path || "");
        for (var i = 0; i < hrefs.length; i++) {
            var href = String(hrefs[i] || "");
            if (!href || href.charAt(0) !== "/" || href.length <= best.length) {
                continue;
            }
            if (path === href || (path.indexOf(href) === 0 && path.charAt(href.length) === "/")) {
                best = href;
            }
        }
        return best;
    }

    // markCurrent sets aria-current="page" on the sidebar link for path and
    // removes it from every other one.
    function markCurrent(path) {
        var links = Array.prototype.slice.call(root.document.querySelectorAll(".admin-sidebar nav a[href]"));
        var current = currentNavHref(links.map(function (a) { return a.getAttribute("href"); }), path);
        links.forEach(function (a) {
            if (current && a.getAttribute("href") === current) {
                a.setAttribute("aria-current", "page");
            } else {
                a.removeAttribute("aria-current");
            }
        });
        return current;
    }

    // syncGroups opens the stored groups plus the current page's group.
    // admin.js calls it after it marks the current link.
    function syncGroups() {
        paintGroups(resolveOpenGroups(parseStoredGroups(storageGet(GROUPS_KEY)), currentGroupId(), groupIds()));
    }

    function bindGroups() {
        groupSections().forEach(function (section) {
            var toggle = section.querySelector(".nav-group-toggle");
            if (!toggle) return;
            toggle.addEventListener("click", function () {
                var next = toggleGroup(openGroupIds(), section.getAttribute("data-nav-group"));
                storageSet(GROUPS_KEY, JSON.stringify(next));
                paintGroups(next);
            });
        });
    }

    function hideTip() {
        var tip = byId("admin-nav-tip");
        if (tip) tip.hidden = true;
    }

    function showTip(target) {
        var layout = byId("admin-layout");
        var tip = byId("admin-nav-tip");
        if (!layout || !tip || layout.getAttribute("data-sidebar") !== "rail") return;
        var label = target.querySelector(".nav-label");
        if (!label) return;
        var rect = target.getBoundingClientRect();
        tip.textContent = label.textContent;
        tip.style.top = (rect.top + rect.height / 2) + "px";
        tip.style.left = (rect.right + 8) + "px";
        tip.hidden = false;
    }

    function bindTips() {
        var sidebar = byId("admin-sidebar");
        if (!sidebar) return;
        function targetOf(event) {
            var node = event.target && event.target.closest ? event.target.closest("a, button") : null;
            return node && sidebar.contains(node) ? node : null;
        }
        sidebar.addEventListener("mouseover", function (e) {
            var t = targetOf(e);
            if (t) showTip(t);
        });
        sidebar.addEventListener("focusin", function (e) {
            var t = targetOf(e);
            if (t) showTip(t);
        });
        sidebar.addEventListener("mouseout", hideTip);
        sidebar.addEventListener("focusout", hideTip);
        sidebar.addEventListener("scroll", hideTip, true);
    }

    function setScopeOpen(open, returnFocus) {
        var toggle = byId("admin-scope-toggle");
        var panel = byId("admin-scope-panel");
        if (!toggle || !panel) return;
        panel.hidden = !open;
        toggle.setAttribute("aria-expanded", open ? "true" : "false");
        if (open) {
            var first = panel.querySelector("select:not([disabled])");
            if (first) first.focus();
        } else if (returnFocus) {
            toggle.focus();
        }
    }

    function bindScope() {
        var toggle = byId("admin-scope-toggle");
        var panel = byId("admin-scope-panel");
        if (!toggle || !panel) return;
        toggle.addEventListener("click", function () {
            setScopeOpen(panel.hidden, false);
        });
        root.document.addEventListener("keydown", function (e) {
            if (e.key === "Escape" && !panel.hidden) {
                setScopeOpen(false, true);
            }
        });
        root.document.addEventListener("click", function (e) {
            if (panel.hidden) return;
            var scope = toggle.closest(".admin-scope");
            if (scope && !scope.contains(e.target)) setScopeOpen(false, false);
        });
    }

    function setScopeSummary(store, language, currency) {
        var summary = byId("admin-scope-summary");
        var toggle = byId("admin-scope-toggle");
        var text = scopeSummary(store, language, currency);
        if (summary) summary.textContent = text;
        if (toggle) toggle.setAttribute("title", "Store, language, and currency: " + text);
    }

    function bootAdminNav() {
        applySidebarMode();
        var collapse = byId("admin-nav-collapse");
        if (collapse) collapse.addEventListener("click", toggleSidebar);
        bindGroups();
        syncGroups();
        bindTips();
        bindScope();
        root.addEventListener("resize", applySidebarMode);
    }

    var api = {
        MODE_KEY: MODE_KEY,
        GROUPS_KEY: GROUPS_KEY,
        resolveSidebarMode: resolveSidebarMode,
        resolveOpenGroups: resolveOpenGroups,
        toggleGroup: toggleGroup,
        parseStoredGroups: parseStoredGroups,
        scopeSummary: scopeSummary,
        currentNavHref: currentNavHref,
        markCurrent: markCurrent,
        syncGroups: syncGroups,
        setScopeSummary: setScopeSummary,
        setScopeOpen: setScopeOpen,
        bootAdminNav: bootAdminNav
    };

    root.ShopandaAdminNav = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    } else {
        bootAdminNav();
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
