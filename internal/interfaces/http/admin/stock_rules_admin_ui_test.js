const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/stock_rules_admin_ui.js");

function fakeForm(values) {
    const elements = {};
    for (const k of Object.keys(values)) {
        elements[k] = { value: values[k] };
    }
    return { elements };
}

test("shop form selects the saved mode", () => {
    assert.match(ui.shopFormHTML({ backorders: "allow" }), /<option value="allow" selected>/);
    assert.match(ui.shopFormHTML({}), /<option value="refuse" selected>/);
    assert.deepEqual(ui.shopPayloadFromForm(fakeForm({ backorders: "allow" })), { backorders: "allow" });
    assert.deepEqual(ui.shopPayloadFromForm(fakeForm({ backorders: "x" })), { backorders: "refuse" });
});

test("product section defaults to the shop setting", () => {
    const html = ui.productSectionHTML({ backorders: "", backorder_limit: null, shop: { backorders: "allow" } });
    assert.match(html, /<option value="" selected>Use shop setting/);
    assert.match(html, /data-stock-rules-shop>Allow</);
    assert.match(html, /placeholder="No limit"/);
});

test("product payload parses the limit", () => {
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "allow", backorder_limit: " 5 " })),
        { payload: { backorders: "allow", backorder_limit: 5, zero_stock_display: "", back_in_stock: "" } });
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "" })),
        { payload: { backorders: "", backorder_limit: null, zero_stock_display: "", back_in_stock: "" } });
    assert.ok(ui.productPayloadFromForm(fakeForm({ backorders: "allow", backorder_limit: "-1" })).error);
    assert.ok(ui.productPayloadFromForm(fakeForm({ backorders: "allow", backorder_limit: "1.5" })).error);
});

test("negative quantity is marked as owed", () => {
    assert.match(ui.quantityCellHTML(-3), /badge-danger.*-3 \(owed\)/);
    assert.equal(ui.quantityCellHTML(4), "4");
});

test("zero stock display on the shop form (PR-1983)", () => {
    const html = ui.shopFormHTML({ backorders: "refuse", zero_stock_display: "hide" });
    assert.match(html, /<select name="zero_stock_display">/);
    assert.match(html, /<option value="hide" selected>/);
    assert.match(ui.shopFormHTML({}), /<option value="out_of_stock" selected>/);
    assert.match(html, /reindex/i);
    assert.deepEqual(ui.shopPayloadFromForm(fakeForm({ backorders: "refuse", zero_stock_display: "show_zero" })),
        { backorders: "refuse", zero_stock_display: "show_zero" });
    assert.deepEqual(ui.shopPayloadFromForm(fakeForm({ backorders: "refuse", zero_stock_display: "bogus" })),
        { backorders: "refuse", zero_stock_display: "out_of_stock" });
});

test("zero stock display on the product section (PR-1983)", () => {
    const html = ui.productSectionHTML({ zero_stock_display: "", shop: { backorders: "refuse", zero_stock_display: "hide" } });
    assert.match(html, /<select name="zero_stock_display"><option value="" selected>Use shop setting/);
    assert.match(html, /data-stock-rules-shop-display>Hide</);
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "", zero_stock_display: "show_zero" })),
        { payload: { backorders: "", backorder_limit: null, zero_stock_display: "show_zero", back_in_stock: "" } });
});

test("back-in-stock switch on the shop form (PR-1984)", () => {
    assert.match(ui.shopFormHTML({ back_in_stock: true }), /<input type="checkbox" name="back_in_stock" value="1" checked>/);
    assert.doesNotMatch(ui.shopFormHTML({}), /name="back_in_stock" value="1" checked/);
    const form = fakeForm({ backorders: "refuse", zero_stock_display: "hide" });
    form.elements.back_in_stock = { checked: true };
    assert.deepEqual(ui.shopPayloadFromForm(form), { backorders: "refuse", zero_stock_display: "hide", back_in_stock: true });
});

test("back-in-stock on the product section (PR-1984)", () => {
    const html = ui.productSectionHTML({ back_in_stock: "off", shop: { back_in_stock: true }, back_in_stock_waiting: { confirmed: 4, pending: 2 } });
    assert.match(html, /<select name="back_in_stock">.*<option value="off" selected>Off/);
    assert.match(html, /data-stock-rules-waiting>4 waiting<\/strong>/);
    assert.match(html, /2 not confirmed yet/);
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "", zero_stock_display: "", back_in_stock: "off" })),
        { payload: { backorders: "", backorder_limit: null, zero_stock_display: "", back_in_stock: "off" } });
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "", zero_stock_display: "" })).payload.back_in_stock, "");
});
