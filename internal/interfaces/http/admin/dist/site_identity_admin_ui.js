// site_identity_admin_ui.js — Appearance → Site Identity helpers (PR-1222).
(function (root) {
    "use strict";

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

    function newSiteIdentityLoadGate() {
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

    function headerContextChangeRequiresRemount(path) {
        return path !== "/admin/appearance/site-identity";
    }

    // Apply PUT only when store id and load-gate generation still match.
    function shouldApplyWriteResult(capturedStoreID, currentStoreID, capturedGen, currentGen) {
        if ((capturedStoreID || "") !== (currentStoreID || "")) {
            return false;
        }
        if (capturedGen !== undefined && currentGen !== undefined && capturedGen !== currentGen) {
            return false;
        }
        return true;
    }

    function normalizePayload(raw) {
        raw = raw || {};
        return {
            store_id: String(raw.store_id || ""),
            title: String(raw.title || ""),
            tagline: String(raw.tagline || ""),
            logo_media_id: String(raw.logo_media_id || ""),
            favicon_media_id: String(raw.favicon_media_id || ""),
            logo_cleared: !!raw.logo_cleared,
            favicon_cleared: !!raw.favicon_cleared,
            logo_url: String(raw.logo_url || ""),
            favicon_url: String(raw.favicon_url || ""),
            logo_legacy_url: String(raw.logo_legacy_url || ""),
            persisted: !!raw.persisted
        };
    }

    function pageShellHTML() {
        return (
            "<h2>Site Identity</h2>" +
            '<div id="site-identity-scope-banner" class="settings-scope-banner"></div>' +
            '<div id="site-identity-msg"></div>' +
            '<div id="site-identity-form-host"></div>'
        );
    }

    function formHTML(payload, opts) {
        opts = opts || {};
        var canWrite = !!opts.hasSettingsWrite;
        var p = normalizePayload(payload);
        var disabled = canWrite ? "" : " disabled";
        var logoPreview = p.logo_url
            ? '<img class="site-identity-preview" src="' + escAttr(p.logo_url) + '" alt="Logo preview">'
            : '<p class="site-identity-preview-empty">No logo set</p>';
        var faviconPreview = p.favicon_url
            ? '<img class="site-identity-preview site-identity-preview--favicon" src="' + escAttr(p.favicon_url) + '" alt="Favicon preview">'
            : '<p class="site-identity-preview-empty">No favicon set</p>';
        var actions = canWrite
            ? '<button type="submit">Save</button>'
            : '<p class="theme-card-meta">Read only — settings.write required</p>';
        return (
            '<form id="site-identity-form" class="settings-form admin-form" data-logo-dirty="false" data-favicon-dirty="false">' +
            '<label>Site title<input type="text" name="title" maxlength="255" value="' + escAttr(p.title) + '"' + disabled + '></label>' +
            '<label>Tagline<input type="text" name="tagline" maxlength="255" value="' + escAttr(p.tagline) + '"' + disabled + '></label>' +
            '<fieldset class="site-identity-media">' +
            "<legend>Logo</legend>" +
            logoPreview +
            '<input type="hidden" name="logo_media_id" value="' + escAttr(p.logo_media_id) + '">' +
            (p.logo_cleared && p.logo_legacy_url
                ? '<p class="site-identity-legacy-note">Legacy store.logo is no longer served after Clear. Config value remains: ' +
                  escText(p.logo_legacy_url) + "</p>"
                : "") +
            (canWrite
                ? '<div class="site-identity-media-actions">' +
                  '<button type="button" class="secondary" id="site-identity-pick-logo">Choose from media</button>' +
                  '<button type="button" class="secondary" id="site-identity-clear-logo">Clear</button>' +
                  "</div>"
                : "") +
            "</fieldset>" +
            '<fieldset class="site-identity-media">' +
            "<legend>Favicon</legend>" +
            faviconPreview +
            '<input type="hidden" name="favicon_media_id" value="' + escAttr(p.favicon_media_id) + '">' +
            (canWrite
                ? '<div class="site-identity-media-actions">' +
                  '<button type="button" class="secondary" id="site-identity-pick-favicon">Choose from media</button>' +
                  '<button type="button" class="secondary" id="site-identity-clear-favicon">Clear</button>' +
                  "</div>"
                : "") +
            "</fieldset>" +
            '<div class="form-actions">' + actions + "</div>" +
            "</form>"
        );
    }

    // Omit media ids unless the user picked or cleared (empty string = Clear).
    function buildPutBody(form) {
        if (!form) {
            return {};
        }
        var body = {
            title: form.elements.title ? form.elements.title.value : "",
            tagline: form.elements.tagline ? form.elements.tagline.value : ""
        };
        if (form.getAttribute("data-logo-dirty") === "true") {
            body.logo_media_id = form.elements.logo_media_id ? form.elements.logo_media_id.value : "";
        }
        if (form.getAttribute("data-favicon-dirty") === "true") {
            body.favicon_media_id = form.elements.favicon_media_id ? form.elements.favicon_media_id.value : "";
        }
        return body;
    }

    function setMediaField(form, fieldName, asset) {
        if (!form || !form.elements[fieldName]) {
            return;
        }
        var input = form.elements[fieldName];
        input.value = asset && asset.id ? String(asset.id) : "";
        if (fieldName === "logo_media_id") {
            form.setAttribute("data-logo-dirty", "true");
        } else if (fieldName === "favicon_media_id") {
            form.setAttribute("data-favicon-dirty", "true");
        }
        var fieldset = input.parentNode;
        while (fieldset && fieldset.tagName !== "FIELDSET") {
            fieldset = fieldset.parentNode;
        }
        if (!fieldset) {
            return;
        }
        var existingImg = fieldset.querySelector("img.site-identity-preview");
        var existingEmpty = fieldset.querySelector(".site-identity-preview-empty");
        var existingNote = fieldset.querySelector(".site-identity-legacy-note");
        if (existingNote && existingNote.parentNode) {
            existingNote.parentNode.removeChild(existingNote);
        }
        var url = asset && asset.url ? String(asset.url) : "";
        var alt = fieldName === "logo_media_id" ? "Logo preview" : "Favicon preview";
        var emptyLabel = fieldName === "logo_media_id" ? "No logo set" : "No favicon set";
        if (url) {
            if (existingEmpty && existingEmpty.parentNode) {
                existingEmpty.parentNode.removeChild(existingEmpty);
            }
            var img = existingImg || document.createElement("img");
            img.className = fieldName === "favicon_media_id"
                ? "site-identity-preview site-identity-preview--favicon"
                : "site-identity-preview";
            img.alt = alt;
            img.src = url;
            if (!existingImg) {
                fieldset.insertBefore(img, input);
            }
            return;
        }
        if (existingImg && existingImg.parentNode) {
            existingImg.parentNode.removeChild(existingImg);
        }
        if (!existingEmpty) {
            var p = document.createElement("p");
            p.className = "site-identity-preview-empty";
            p.textContent = emptyLabel;
            fieldset.insertBefore(p, input);
        }
    }

    var api = {
        escAttr: escAttr,
        escText: escText,
        newSiteIdentityLoadGate: newSiteIdentityLoadGate,
        headerContextChangeRequiresRemount: headerContextChangeRequiresRemount,
        shouldApplyWriteResult: shouldApplyWriteResult,
        normalizePayload: normalizePayload,
        pageShellHTML: pageShellHTML,
        formHTML: formHTML,
        buildPutBody: buildPutBody,
        setMediaField: setMediaField
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaSiteIdentityAdminUI = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
