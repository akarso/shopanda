// themes_admin_ui.js — Appearance → Themes helpers (PR-1221).
(function (root) {
    "use strict";

    var MAX_SCREENSHOT_BYTES = 2 * 1024 * 1024;

    function escAttr(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/"/g, "&quot;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function escText(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function newThemesLoadGate() {
        var seq = 0;
        return {
            start: function (storeID) {
                seq += 1;
                var id = seq;
                var captured = storeID || "";
                return {
                    generation: id,
                    storeID: captured,
                    isCurrent: function (currentStoreID) {
                        return id === seq && captured === (currentStoreID || "");
                    }
                };
            }
        };
    }

    function normalizeThemesPayload(data) {
        var themes = [];
        var active = { code: "", warning: "" };
        if (!data || typeof data !== "object") {
            return { themes: themes, active: active };
        }
        var list = Array.isArray(data.themes) ? data.themes : [];
        for (var i = 0; i < list.length; i++) {
            var row = list[i] || {};
            themes.push({
                code: String(row.code || ""),
                name: String(row.name || row.code || ""),
                parent: String(row.parent || ""),
                has_screenshot: !!row.has_screenshot
            });
        }
        if (data.active && typeof data.active === "object") {
            active.code = String(data.active.code || "");
            active.warning = String(data.active.warning || "");
        }
        return { themes: themes, active: active };
    }

    function canActivate(hasSettingsWrite) {
        return !!hasSettingsWrite;
    }

    function setPreviewFallback(box, text) {
        if (!box) {
            return;
        }
        while (box.firstChild) {
            box.removeChild(box.firstChild);
        }
        var fallback = document.createElement("div");
        fallback.className = "theme-card-fallback";
        fallback.textContent = text || "Preview unavailable";
        box.appendChild(fallback);
    }

    // applyPreviewImage sets img via DOM properties (never innerHTML) so theme
    // names with quotes cannot break out of attributes.
    function applyPreviewImage(box, objectURL, name) {
        if (!box || !objectURL) {
            return null;
        }
        while (box.firstChild) {
            box.removeChild(box.firstChild);
        }
        var img = document.createElement("img");
        img.alt = (name || "Theme") + " screenshot";
        img.src = objectURL;
        box.appendChild(img);
        return img;
    }

    function themeCardHTML(theme, activeCode, opts) {
        opts = opts || {};
        var isActive = theme.code && theme.code === activeCode;
        var write = canActivate(opts.hasSettingsWrite);
        var activating = opts.activatingCode && opts.activatingCode === theme.code;
        var preview = theme.has_screenshot
            ? '<div class="theme-card-preview" data-theme-preview="' + escAttr(theme.code) + '"><div class="theme-card-fallback">Loading…</div></div>'
            : '<div class="theme-card-preview"><div class="theme-card-fallback">No screenshot</div></div>';
        var parentLine = theme.parent
            ? '<p class="theme-card-meta">Parent: ' + escText(theme.parent) + "</p>"
            : "";
        var action;
        if (isActive) {
            action = '<span class="theme-card-badge">Active</span>';
        } else if (write) {
            action = '<button type="button" class="theme-activate-btn" data-theme-code="' + escAttr(theme.code) + '"' +
                (activating || opts.activatingCode ? " disabled" : "") + ">" +
                (activating ? "Activating…" : "Activate") + "</button>";
        } else {
            action = '<span class="theme-card-meta">Read only</span>';
        }
        return (
            '<article class="theme-card" data-theme-code="' + escAttr(theme.code) + '">' +
            preview +
            '<div class="theme-card-body">' +
            "<h3>" + escText(theme.name || theme.code) + "</h3>" +
            '<p class="theme-card-meta"><code>' + escText(theme.code) + "</code></p>" +
            parentLine +
            '<div class="theme-card-actions">' + action + "</div>" +
            "</div></article>"
        );
    }

    function themesGridHTML(themes, activeCode, opts) {
        if (!themes || !themes.length) {
            return '<p role="status">No themes found under the configured themes directory.</p>';
        }
        var parts = ['<div class="theme-grid">'];
        for (var i = 0; i < themes.length; i++) {
            parts.push(themeCardHTML(themes[i], activeCode, opts));
        }
        parts.push("</div>");
        return parts.join("");
    }

    function updateActivateButtons(host, activeCode, activatingCode, hasSettingsWrite) {
        if (!host) {
            return;
        }
        host.querySelectorAll(".theme-card").forEach(function (card) {
            var code = card.getAttribute("data-theme-code") || "";
            var actions = card.querySelector(".theme-card-actions");
            if (!actions) {
                return;
            }
            while (actions.firstChild) {
                actions.removeChild(actions.firstChild);
            }
            if (code && code === activeCode) {
                var badge = document.createElement("span");
                badge.className = "theme-card-badge";
                badge.textContent = "Active";
                actions.appendChild(badge);
                return;
            }
            if (!hasSettingsWrite) {
                var ro = document.createElement("span");
                ro.className = "theme-card-meta";
                ro.textContent = "Read only";
                actions.appendChild(ro);
                return;
            }
            var btn = document.createElement("button");
            btn.type = "button";
            btn.className = "theme-activate-btn";
            btn.setAttribute("data-theme-code", code);
            var busy = !!(activatingCode);
            btn.disabled = busy;
            btn.textContent = (activatingCode === code) ? "Activating…" : "Activate";
            actions.appendChild(btn);
        });
    }

    function pageShellHTML() {
        return (
            "<h2>Themes</h2>" +
            '<div id="themes-scope-banner" class="settings-scope-banner"></div>' +
            '<div id="themes-warning" class="settings-scope-banner" hidden></div>' +
            '<div id="themes-msg"></div>' +
            '<div id="themes-grid-host"></div>'
        );
    }

    function headerContextChangeRequiresRemount(path) {
        return path !== "/admin/appearance/themes";
    }

    var api = {
        MAX_SCREENSHOT_BYTES: MAX_SCREENSHOT_BYTES,
        escAttr: escAttr,
        escText: escText,
        newThemesLoadGate: newThemesLoadGate,
        normalizeThemesPayload: normalizeThemesPayload,
        canActivate: canActivate,
        setPreviewFallback: setPreviewFallback,
        applyPreviewImage: applyPreviewImage,
        themeCardHTML: themeCardHTML,
        themesGridHTML: themesGridHTML,
        updateActivateButtons: updateActivateButtons,
        pageShellHTML: pageShellHTML,
        headerContextChangeRequiresRemount: headerContextChangeRequiresRemount
    };

    root.ShopandaThemesAdminUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
