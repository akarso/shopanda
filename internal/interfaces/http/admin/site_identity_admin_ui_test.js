"use strict";

const { describe, it } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const ui = require("./dist/site_identity_admin_ui.js");

describe("site identity admin ui", () => {
    it("keeps hostile title out of attributes", () => {
        const html = ui.formHTML({
            title: `"><img src=x onerror=alert(1)>`,
            tagline: "ok",
            logo_media_id: "",
            favicon_media_id: ""
        }, { hasSettingsWrite: true });
        assert.match(html, /value="&quot;&gt;&lt;img src=x onerror=alert\(1\)&gt;"/);
        assert.doesNotMatch(html, /value=""><img/);
    });

    it("gates write controls on settings.write", () => {
        const ro = ui.formHTML({}, { hasSettingsWrite: false });
        assert.doesNotMatch(ro, /site-identity-pick-logo/);
        assert.match(ro, /Read only/);
        const rw = ui.formHTML({}, { hasSettingsWrite: true });
        assert.match(rw, /site-identity-pick-logo/);
    });

    it("buildPutBody omits media ids until dirty", () => {
        const fake = {
            elements: {
                title: { value: "T" },
                tagline: { value: "G" },
                logo_media_id: { value: "" },
                favicon_media_id: { value: "a1" }
            },
            getAttribute: function (name) {
                if (name === "data-logo-dirty") return "false";
                if (name === "data-favicon-dirty") return "false";
                return null;
            }
        };
        assert.deepEqual(ui.buildPutBody(fake), { title: "T", tagline: "G" });
    });

    it("buildPutBody includes cleared logo when dirty", () => {
        const fake = {
            elements: {
                title: { value: "T" },
                tagline: { value: "" },
                logo_media_id: { value: "" },
                favicon_media_id: { value: "" }
            },
            getAttribute: function (name) {
                if (name === "data-logo-dirty") return "true";
                if (name === "data-favicon-dirty") return "false";
                return null;
            }
        };
        assert.deepEqual(ui.buildPutBody(fake), {
            title: "T",
            tagline: "",
            logo_media_id: ""
        });
    });

    it("index.html wires Appearance Site Identity", () => {
        const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
        assert.match(index, /href="\/admin\/appearance\/site-identity"/);
        assert.match(index, /site_identity_admin_ui\.js/);
        const sitePos = index.indexOf("site_identity_admin_ui.js");
        const adminPos = index.indexOf('src="/admin/admin.js"');
        assert.ok(sitePos >= 0 && adminPos > sitePos);
    });

    it("headerContextChangeRequiresRemount skips site-identity", () => {
        assert.equal(ui.headerContextChangeRequiresRemount("/admin/appearance/site-identity"), false);
        assert.equal(ui.headerContextChangeRequiresRemount("/admin/appearance/themes"), true);
    });

    it("shouldApplyWriteResult requires store and generation", () => {
        assert.equal(ui.shouldApplyWriteResult("s1", "s1", 1, 1), true);
        assert.equal(ui.shouldApplyWriteResult("s1", "s2", 1, 1), false);
        assert.equal(ui.shouldApplyWriteResult("s1", "s1", 1, 2), false);
    });

    it("admin.js consults Site Identity remount before Store Information", () => {
        const admin = fs.readFileSync(path.join(__dirname, "dist", "admin.js"), "utf8");
        const sitePos = admin.indexOf("ShopandaSiteIdentityAdminUI.headerContextChangeRequiresRemount");
        const storePos = admin.indexOf("ShopandaStoreInformationAdminUI.headerContextChangeRequiresRemount");
        assert.ok(sitePos >= 0, "admin.js must call Site Identity remount helper");
        assert.ok(storePos > sitePos, "Site Identity remount must run before Store Information return");
        assert.match(admin, /shouldApplyWriteResult\(/);
        assert.match(admin, /siteIdentityWriteStillLive/);
    });
});
