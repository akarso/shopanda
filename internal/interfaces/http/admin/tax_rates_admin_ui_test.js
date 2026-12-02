"use strict";

const { describe, it } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const ui = require("./dist/tax_rates_admin_ui.js");

describe("tax rates admin ui", () => {
    it("escapes country text in the table", () => {
        const html = ui.tableHTML([{ country: "<de>", class: "standard", store_id: "", rate: 1900, id: "abc" }], false);
        assert.match(html, /&lt;de&gt;/);
        assert.doesNotMatch(html, /<de>/);
        assert.match(html, /\(global\)/);
        assert.doesNotMatch(html, /data-tax-rate-delete/);
    });

    it("offers remove only when the operator can write", () => {
        const html = ui.tableHTML([{ id: 'a"b', country: "DE", class: "standard", rate: 1900 }], true);
        assert.match(html, /data-tax-rate-delete="a&quot;b"/);
    });

    it("gates the save form on settings.write and known stores", () => {
        assert.match(ui.formHTML(false, [], true), /Read only/);
        assert.doesNotMatch(ui.formHTML(false, [], true), /tax-rates-save/);
        assert.match(ui.formHTML(true, [], false), /Stores could not be loaded/);
        assert.doesNotMatch(ui.formHTML(true, [], false), /tax-rates-save/);
        const form = ui.formHTML(true, [{ id: "store-1", name: "Berlin", code: "ber" }], true);
        assert.match(form, /id="tax-rates-save"/);
        assert.match(form, /value="store-1"/);
        assert.match(form, /Berlin \(ber\)/);
        assert.doesNotMatch(form, /placeholder="empty = global"/);
        for (const cls of ["standard", "reduced", "digital", "zero"]) {
            assert.match(form, new RegExp('value="' + cls + '"'));
        }
    });

    it("buildSaveBody rejects empty, fractional, negative, and oversized rates", () => {
        assert.match(ui.buildSaveBody({ country: "DE", class: "standard", store_id: "", rate: "" }).error, /required/i);
        assert.match(ui.buildSaveBody({ country: "DE", class: "standard", store_id: "", rate: "19.5" }).error, /whole number/);
        assert.match(ui.buildSaveBody({ country: "DE", class: "standard", store_id: "", rate: "-1" }).error, /negative/);
        assert.match(ui.buildSaveBody({ country: "DE", class: "zero", store_id: "", rate: "100" }).error, /rate of 0/);
        assert.match(ui.buildSaveBody({ country: "DE", class: "digital", store_id: "", rate: "0" }).error, /class zero/);
        assert.match(ui.buildSaveBody({ country: "DE", class: "standard", store_id: "", rate: "10001" }).error, /10000/);
        const zero = ui.buildSaveBody({ country: " DE ", class: "Zero", store_id: "", rate: "0" });
        assert.deepEqual(zero.body, { country: "DE", class: "zero", store_id: "", rate: 0 });
        const ok = ui.buildSaveBody({ country: " de ", class: "digital", store_id: " store-1 ", rate: "2000" });
        assert.deepEqual(ok.body, { country: "de", class: "digital", store_id: "store-1", rate: 2000 });
    });

    it("success copy names the mirror only for a positive standard save", () => {
        assert.match(ui.successCopy({ class: "standard", rate: 1900 }), /missing digital/);
        assert.match(ui.successCopy({ class: "standard", rate: 1900 }), /including 0/);
        assert.equal(ui.successCopy({ class: "digital", rate: 2000 }), "Saved.");
        assert.equal(ui.successCopy({ class: "reduced", rate: 700 }), "Saved.");
        assert.equal(ui.successCopy({ class: "zero", rate: 0 }), "Saved.");
        assert.equal(ui.successCopy({ class: "standard", rate: 0 }), "Saved.");
    });

    it("keeps a successful save distinct from a failed list refresh", () => {
        const put = { data: { id: "row-1", country: "fr", class: "digital", store_id: "", rate: 2000 } };
        const prior = [{ id: "old", country: "DE", class: "standard", store_id: "", rate: 1900 }];
        const failed = ui.afterSave(put, { failed: true, rates: prior });
        assert.equal(failed.saved, true);
        assert.equal(failed.isError, true);
        assert.match(failed.message, /Saved, but the list could not be refreshed/);
        assert.doesNotMatch(failed.message, /Failed to save/);
        assert.equal(failed.rates.length, 2);
        assert.equal(failed.rates[1].country, "FR");
        assert.equal(failed.rates[1].class, "digital");

        const standard = ui.afterSave(
            { data: { id: "std", country: "DE", class: "standard", store_id: "", rate: 1900 } },
            { failed: true, rates: [] }
        );
        assert.match(standard.message, /missing digital row/);
        assert.match(standard.message, /including 0/);
        assert.equal(standard.rates.filter((row) => row.class === "digital" && !row.id).length, 1);
        assert.equal(standard.notices.length, 0);

        const keptZero = ui.afterSave(
            { data: { id: "std", country: "DE", class: "standard", store_id: "", rate: 2100 } },
            { failed: true, rates: [{ id: "dig", country: "DE", class: "digital", store_id: "", rate: 0 }] }
        );
        assert.match(keptZero.message, /including 0/);
        assert.equal(keptZero.rates.find((row) => row.class === "digital").rate, 0);
        assert.equal(keptZero.notices[0].code, "digital_zero");

        const missing = ui.afterSave(put, { response: { error: { message: "nope" } }, rates: prior });
        assert.match(missing.message, /Saved, but the list could not be refreshed/);
        assert.equal(missing.rates.length, 2);

        const ok = ui.afterSave(put, { response: { data: { rates: [{ country: "FR" }], notices: [{ message: "flag" }] } } });
        assert.equal(ok.isError, false);
        assert.equal(ok.message, "Saved.");
        assert.equal(ok.rates[0].country, "FR");
        assert.equal(ok.notices[0].message, "flag");

        const rejected = ui.afterSave({ error: { message: "no" } }, null);
        assert.equal(rejected.saved, false);
        assert.match(rejected.message, /Failed to save/);
    });

    it("names a failed refresh after delete as removed, and drops that row", () => {
        const prior = [
            { id: "std", country: "DE", class: "standard", store_id: "", rate: 1900 },
            { id: "dig", country: "DE", class: "digital", store_id: "", rate: 1900 }
        ];
        const failed = ui.afterDelete({ data: { id: "std" } }, { failed: true, rates: prior });
        assert.equal(failed.saved, true);
        assert.match(failed.message, /Removed, but the list could not be refreshed/);
        assert.match(failed.message, /leaves its digital row/);
        assert.doesNotMatch(failed.message, /Saved/);
        assert.deepEqual(failed.rates.map((row) => row.id), ["dig"]);
        assert.equal(failed.notices.length, 0);

        const ok = ui.afterDelete(
            { data: { id: "std" } },
            { response: { data: { rates: [{ id: "dig", country: "DE", class: "digital", rate: 1900 }], notices: [] } } }
        );
        assert.equal(ok.isError, false);
        assert.equal(ok.message, ui.removedCopy());
        assert.equal(ok.rates[0].id, "dig");

        const rejected = ui.afterDelete({ error: { message: "no" } }, { failed: true, rates: prior });
        assert.equal(rejected.saved, false);
        assert.match(rejected.message, /Failed to remove/);
        assert.equal(rejected.rates, undefined);
    });

    it("index.html wires Settings Tax before admin.js", () => {
        const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
        assert.match(index, /href="\/admin\/settings\/tax"/);
        const uiPos = index.indexOf('src="/admin/tax_rates_admin_ui.js"');
        const adminPos = index.indexOf('src="/admin/admin.js"');
        assert.ok(uiPos >= 0 && adminPos > uiPos);
    });
});
