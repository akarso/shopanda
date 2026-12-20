"use strict";

const { describe, it } = require("node:test");
const assert = require("node:assert/strict");

globalThis.ShopandaTaxRatesAdminUI = require("./dist/tax_rates_admin_ui.js");
const field = require("./dist/product_tax_class_field.js");

// PR-1913e: product tax class select.
describe("product tax class field", () => {
    it("selects the shop default when the product has no class", () => {
        const html = field.fieldHTML("", null);
        assert.match(html, /<option value="" selected>Shop default<\/option>/);
        assert.match(html, /<option value="reduced">Reduced<\/option>/);
        assert.match(html, /name="tax_class"/);
    });

    it("selects the stored class and shows rate hints", () => {
        const hints = { rates: [{ country: "PL", class: "reduced", rate: 800 }, { country: "PL", class: "standard", rate: 2300 }], country: "PL", storeID: "", defaultClass: "standard" };
        const html = field.fieldHTML("reduced", hints);
        assert.match(html, /<option value="reduced" selected>Reduced — 8% in PL<\/option>/);
        assert.match(html, /<option value="">Shop default \(Standard — 23% in PL\)<\/option>/);
        assert.match(html, /Zero — no rate for PL yet/);
    });

    it("keeps an unknown stored class selected instead of changing it", () => {
        const html = field.fieldHTML('lux"', null);
        assert.match(html, /<option value="lux&quot;" selected>lux&quot; \(unknown\)<\/option>/);
    });

    it("reads the class from API products", () => {
        assert.equal(field.pickTaxClass({ TaxClass: "Reduced" }), "reduced");
        assert.equal(field.pickTaxClass({ tax_class: "" }), "");
        assert.equal(field.pickTaxClass(null), "");
    });

    it("sends the select value, empty for the default", () => {
        const payload = {};
        field.appendPayload({ elements: { tax_class: { value: "" } } }, payload);
        assert.deepEqual(payload, { tax_class: "" });
        field.appendPayload({ elements: { tax_class: { value: "zero" } } }, payload);
        assert.equal(payload.tax_class, "zero");
        const untouched = {};
        field.appendPayload({ elements: {} }, untouched);
        assert.deepEqual(untouched, {});
    });
});
