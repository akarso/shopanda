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
        const blocked = ui.formHTML(true, [], true, false);
        assert.match(blocked, /rate list did not load/);
        assert.match(blocked, /id="tax-rates-reload"/);
        assert.match(blocked, /class="admin-form-actions"/);
        assert.doesNotMatch(blocked, /tax-rates-save/);
        const readOnlyBlocked = ui.formHTML(false, [], true, false);
        assert.match(readOnlyBlocked, /rate list did not load/);
        assert.match(readOnlyBlocked, /id="tax-rates-reload"/);
        assert.match(readOnlyBlocked, /Read only/);
        assert.doesNotMatch(readOnlyBlocked, /tax-rates-save/);
        const form = ui.formHTML(true, [{ id: "store-1", name: "Berlin", code: "ber" }], true);
        assert.match(form, /id="tax-rates-save"/);
        assert.match(form, /class="admin-form-actions"/);
        assert.match(form, /Save rate/);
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

        const cold = ui.afterSave(
            { data: { id: "row", country: "DE", class: "digital", store_id: "", rate: 2000 } },
            { failed: true, rates: [], hydrated: false }
        );
        assert.match(cold.message, /Saved, but the list could not be refreshed/);
        assert.match(cold.message, /never loaded/);
        assert.equal(cold.rates, undefined);
    });

    it("retries the list once, then keeps the patched rows", async () => {
        const prior = [
            { id: "std", country: "DE", class: "standard", store_id: "", rate: 1900 },
            { id: "dig", country: "DE", class: "digital", store_id: "", rate: 1900 }
        ];
        const server = { data: { rates: [{ id: "server", country: "FR", class: "digital", store_id: "", rate: 2000 }], notices: [{ message: "from-server" }] } };
        let calls = 0;
        const recovered = await ui.refreshAfterWrite(function () {
            calls += 1;
            if (calls === 1) {
                return Promise.reject(new Error("down"));
            }
            return Promise.resolve(server);
        }, function (listResult) {
            listResult.rates = prior;
            listResult.hydrated = true;
            return ui.afterSave({ data: { id: "row", country: "DE", class: "digital", store_id: "", rate: 2000 } }, listResult);
        });
        assert.equal(calls, 2);
        assert.equal(recovered.isError, false);
        assert.equal(recovered.rates[0].id, "server");
        assert.equal(recovered.notices[0].message, "from-server");

        let failures = 0;
        const both = await ui.refreshAfterWrite(function () {
            failures += 1;
            return Promise.reject(new Error("down"));
        }, function (listResult) {
            listResult.rates = prior.slice();
            listResult.hydrated = true;
            return ui.afterDelete({ data: { id: "std" } }, listResult);
        });
        assert.equal(failures, 2);
        assert.match(both.message, /^Removed, but the list could not be refreshed/);
        assert.doesNotMatch(both.message, /Saved/);
        assert.deepEqual(both.rates.map((row) => row.id), ["dig"]);
    });

    it("retries when the list resolves an error body", async () => {
        const prior = [{ id: "old", country: "DE", class: "standard", store_id: "", rate: 1900 }];
        const saved = { id: "row", country: "FR", class: "digital", store_id: "", rate: 2000 };
        const server = { data: { rates: [{ id: "server", country: "FR", class: "digital", store_id: "", rate: 2000 }], notices: [] } };
        let failed = 0;
        const stuck = await ui.refreshAfterWrite(function () {
            failed += 1;
            return Promise.resolve({ error: { message: "nope" } });
        }, function (listResult) {
            listResult.rates = prior.slice();
            listResult.hydrated = true;
            return ui.afterSave({ data: saved }, listResult);
        });
        assert.equal(failed, 2);
        assert.match(stuck.message, /^Saved, but the list could not be refreshed/);
        assert.equal(stuck.rates.some((row) => row.id === "row"), true);

        let calls = 0;
        const recovered = await ui.refreshAfterWrite(function () {
            calls += 1;
            if (calls === 1) {
                return Promise.resolve({ error: { message: "nope" } });
            }
            return Promise.resolve(server);
        }, function (listResult) {
            listResult.rates = prior.slice();
            listResult.hydrated = true;
            return ui.afterSave({ data: saved }, listResult);
        });
        assert.equal(calls, 2);
        assert.equal(recovered.isError, false);
        assert.equal(recovered.rates[0].id, "server");
    });

    it("clears the load error after a successful list", () => {
        const failed = ui.afterLoad({ error: { message: "nope" } });
        assert.equal(failed.ok, false);
        assert.equal(failed.clearMessage, false);
        assert.match(failed.message, /Failed to load tax rates/);

        const forbidden = ui.afterLoad({ error: { code: "forbidden" } });
        assert.equal(forbidden.forbidden, true);
        assert.equal(forbidden.clearMessage, false);

        const ok = ui.afterLoad({ data: { rates: [{ id: "a", country: "DE" }], notices: [{ message: "flag" }] } });
        assert.equal(ok.ok, true);
        assert.equal(ok.clearMessage, true);
        assert.equal(ok.rates[0].id, "a");
        assert.equal(ok.notices[0].message, "flag");

        assert.equal(ui.pageUpdateFailure("save"), "Saved, but the page could not be updated.");
        assert.equal(ui.pageUpdateFailure("remove"), "Removed, but the page could not be updated.");
        assert.doesNotMatch(ui.pageUpdateFailure("remove"), /Failed to remove/);
        assert.doesNotMatch(ui.pageUpdateFailure("save"), /Failed to save/);
    });

    it("index.html wires Settings Tax before admin.js", () => {
        const index = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
        assert.match(index, /href="\/admin\/settings\/tax"/);
        const uiPos = index.indexOf('src="/admin/tax_rates_admin_ui.js"');
        const adminPos = index.indexOf('src="/admin/admin.js"');
        assert.ok(uiPos >= 0 && adminPos > uiPos);
    });
});

describe("tax rules (PR-1913c)", () => {
    const rates = [
        { country: "PL", class: "standard", store_id: "", rate: 2300 },
        { country: "PL", class: "reduced", store_id: "", rate: 800 },
        { country: "PL", class: "reduced", store_id: "store-pl", rate: 500 },
        { country: "DE", class: "reduced", store_id: "", rate: 700 },
        { country: "PL", class: "zero", store_id: "", rate: 0 },
    ];

    it("formats basis points as a percentage", () => {
        assert.equal(ui.formatRatePercent(2300), "23%");
        assert.equal(ui.formatRatePercent(550), "5.5%");
        assert.equal(ui.formatRatePercent(0), "0%");
        assert.equal(ui.formatRatePercent(1234), "12.34%");
    });

    it("finds the store's rate before the global one", () => {
        assert.equal(ui.rateFor(rates, "PL", "reduced", "store-pl").rate, 500);
        assert.equal(ui.rateFor(rates, "pl", "reduced", "store-other").rate, 800);
        assert.equal(ui.rateFor(rates, "PL", "digital", ""), null);
    });

    it("labels each class with the rate it gives in the store country", () => {
        assert.equal(ui.classOptionLabel("standard", rates, "PL", ""), "Standard — 23% in PL");
        assert.equal(ui.classOptionLabel("reduced", rates, "PL", "store-pl"), "Reduced — 5% in PL");
        assert.equal(ui.classOptionLabel("digital", rates, "PL", ""), "Digital — no rate for PL yet");
        assert.equal(ui.classOptionLabel("zero", rates, "", ""), "Zero");
    });

    it("renders a select of the four known classes with the current one chosen", () => {
        const html = ui.rulesFormHTML({ defaultClass: "reduced", included: true, rates: rates, country: "PL", storeID: "", canWrite: true });
        const options = html.match(/<option value="([a-z]+)"/g).map((o) => o.slice(15, -1));
        assert.deepEqual(options, ["standard", "reduced", "zero", "digital"]);
        assert.match(html, /<option value="reduced" selected>Reduced — 8% in PL<\/option>/);
        assert.match(html, /name="tax_included" checked/);
        assert.match(html, /not a percentage/);
        assert.match(html, /href="#tax-rates-table"/);
        assert.doesNotMatch(html, /<input name="default_class"/);
    });

    it("treats free text saved before the select as standard", () => {
        const html = ui.rulesFormHTML({ defaultClass: "23%", included: false, rates: [], country: "PL", storeID: "", canWrite: true });
        assert.match(html, /<option value="standard" selected>/);
        assert.doesNotMatch(html, /name="tax_included" checked/);
    });

    it("explains what Prices include tax changes (PR-1913g)", () => {
        const html = ui.rulesFormHTML({ defaultClass: "standard", included: true, rates: [], country: "PL", storeID: "", canWrite: true });
        assert.match(html, /already contain VAT/);
        assert.match(html, /Orders already placed keep their amounts/);
    });

    it("is read only without settings.write", () => {
        const html = ui.rulesFormHTML({ defaultClass: "standard", included: false, rates: [], country: "PL", storeID: "", canWrite: false });
        assert.match(html, /<select name="default_class" disabled>/);
        assert.doesNotMatch(html, /type="submit"/);
    });

    it("escapes the country in hints", () => {
        assert.doesNotMatch(ui.rulesFormHTML({ defaultClass: "standard", rates: [], country: "<x>", canWrite: true }), /<x>/);
    });

    it("builds the config entries to save", () => {
        assert.deepEqual(ui.rulesSaveEntries({ default_class: "Reduced", tax_included: true, display_tax_rate: true }), {
            "tax.default_class": "reduced",
            "tax.included": true,
            "tax.display_tax_rate": true,
            "tax.display_net_price": false,
            "tax.display_tax_amount": false,
        });
    });

    // PR-1913d: product page VAT note switches.
    it("renders the product page switches as given", () => {
        const html = ui.rulesFormHTML({
            defaultClass: "standard", included: true, rates: [], country: "PL", canWrite: true,
            displayTaxRate: true, displayNetPrice: false, displayTaxAmount: true,
            badges: { display_net_price: '<span class="badge">store</span>' },
        });
        assert.match(html, /name="display_tax_rate" checked>/);
        assert.match(html, /name="display_net_price"> Show net price<span class="badge">store<\/span>/);
        assert.match(html, /name="display_tax_amount" checked>/);
        assert.match(html, /always shows the price the shopper pays, with VAT/);
    });

    it("disables the product page switches without write access", () => {
        const html = ui.rulesFormHTML({ defaultClass: "standard", rates: [], country: "PL", canWrite: false });
        for (const name of ["display_tax_rate", "display_net_price", "display_tax_amount"]) {
            assert.match(html, new RegExp('name="' + name + '" disabled>'));
        }
    });

    it("lists each switch with its config key", () => {
        assert.deepEqual(ui.displaySwitches.map((sw) => sw[2]), ["tax.display_tax_rate", "tax.display_net_price", "tax.display_tax_amount"]);
    });
});
