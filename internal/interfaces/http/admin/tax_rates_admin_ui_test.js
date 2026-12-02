"use strict";

const { describe, it } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const ui = require("./dist/tax_rates_admin_ui.js");

describe("tax rates admin ui", () => {
    it("escapes country text in the table", () => {
        const html = ui.tableHTML([{ country: "<de>", class: "standard", store_id: "", rate: 1900 }]);
        assert.match(html, /&lt;de&gt;/);
        assert.doesNotMatch(html, /<de>/);
        assert.match(html, /\(global\)/);
    });

    it("gates the save form on settings.write", () => {
        assert.match(ui.formHTML(false), /Read only/);
        assert.doesNotMatch(ui.formHTML(false), /tax-rates-save/);
        assert.match(ui.formHTML(true), /id="tax-rates-save"/);
    });

    it("buildSaveBody rejects a fractional rate", () => {
        const bad = ui.buildSaveBody({ country: "DE", class: "standard", store_id: "", rate: "19.5" });
        assert.equal(typeof bad.error, "string");
        const ok = ui.buildSaveBody({ country: " de ", class: "digital", store_id: " store-1 ", rate: "2000" });
        assert.deepEqual(ok.body, { country: "de", class: "digital", store_id: "store-1", rate: 2000 });
    });

    it("index.html wires Settings Tax before admin.js", () => {
        const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
        assert.match(index, /href="\/admin\/settings\/tax"/);
        const uiPos = index.indexOf('src="/admin/tax_rates_admin_ui.js"');
        const adminPos = index.indexOf('src="/admin/admin.js"');
        assert.ok(uiPos >= 0 && adminPos > uiPos);
    });
});
