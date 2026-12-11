"use strict";

const { describe, it } = require("node:test");
const assert = require("node:assert/strict");

const ui = require("./dist/price_currency_admin_ui.js");

const mix = {
    store_currency: "PLN",
    total_rows: 6,
    movable_rows: 5,
    currencies: [
        { currency: "EUR", rows: 5, store_rows: 2, global_rows: 3, movable: 4 },
        { currency: "<b>", rows: 1, store_rows: 1, global_rows: 0, movable: 1 },
    ],
};

describe("price currency admin ui", () => {
    it("shows nothing when all prices are in the store currency", () => {
        assert.equal(ui.warningHTML({ store_currency: "PLN", total_rows: 0, movable_rows: 0, currencies: [] }, true), "");
    });

    it("lists counts per currency and escapes codes", () => {
        const html = ui.warningHTML(mix, true);
        assert.match(html, /6 price rows are not in PLN, the store currency/);
        assert.match(html, /EUR: 5 \(2 for this store, 3 global\)/);
        assert.match(html, /&lt;b&gt;: 1/);
        assert.doesNotMatch(html, /<b>:/);
        assert.match(html, /1 price row cannot be moved/);
        assert.match(html, /id="price-currency-relabel">Move these prices to PLN</);
    });

    it("uses singular wording for one row", () => {
        const one = { store_currency: "PLN", total_rows: 1, movable_rows: 1, currencies: [{ currency: "EUR", rows: 1, store_rows: 1, global_rows: 0, movable: 1 }] };
        assert.match(ui.warningHTML(one, true), /1 price row is not in PLN/);
        assert.match(ui.confirmText(one), /^Change the currency of 1 price row to PLN\?/);
    });

    it("hides the button without products.write or with nothing movable", () => {
        assert.doesNotMatch(ui.warningHTML(mix, false), /price-currency-relabel/);
        const stuck = Object.assign({}, mix, { movable_rows: 0 });
        assert.doesNotMatch(ui.warningHTML(stuck, true), /price-currency-relabel/);
        assert.match(ui.warningHTML(stuck, true), /6 price rows cannot be moved/);
    });

    it("states how many rows change in the confirmation", () => {
        const text = ui.confirmText(mix);
        assert.match(text, /^Change the currency of 5 price rows to PLN\?/);
        assert.match(text, /no exchange rate is applied/);
        assert.match(text, /1 price row is left unchanged because the same variant already has another price/);
    });

    it("reports moved and skipped rows with SKUs", () => {
        assert.equal(ui.resultText({ moved: 1, currency: "PLN", skipped: 0 }), "Moved 1 price row to PLN.");
        const text = ui.resultText({ moved: 4, currency: "PLN", skipped: 2, skipped_skus: ["A-1", "B-2"] });
        assert.match(text, /^Moved 4 price rows to PLN\. Skipped 2 price rows \(for example SKU A-1, B-2\)/);
        assert.match(text, /Fix them on the product\.$/);
    });

    it("builds the store endpoints", () => {
        assert.equal(ui.mixURL("a/b"), "/admin/stores/a%2Fb/price-currency");
        assert.equal(ui.relabelURL("s1"), "/admin/stores/s1/price-currency/relabel");
    });
});
