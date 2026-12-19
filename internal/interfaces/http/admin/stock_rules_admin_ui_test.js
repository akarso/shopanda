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
        { payload: { backorders: "allow", backorder_limit: 5, zero_stock_display: "", back_in_stock: "", track_stock: "" } });
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "" })),
        { payload: { backorders: "", backorder_limit: null, zero_stock_display: "", back_in_stock: "", track_stock: "" } });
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
        { payload: { backorders: "", backorder_limit: null, zero_stock_display: "show_zero", back_in_stock: "", track_stock: "" } });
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
        { payload: { backorders: "", backorder_limit: null, zero_stock_display: "", back_in_stock: "off", track_stock: "" } });
    assert.deepEqual(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "", zero_stock_display: "" })).payload.back_in_stock, "");
});

test("track stock on the shop form (PR-1982b)", () => {
    assert.match(ui.shopFormHTML({}), /<input type="checkbox" name="track_stock" value="1" checked> Track stock/);
    assert.match(ui.shopFormHTML({ track_stock: true }), /name="track_stock" value="1" checked/);
    assert.doesNotMatch(ui.shopFormHTML({ track_stock: false }), /name="track_stock" value="1" checked/);
    const form = fakeForm({ backorders: "refuse" });
    form.elements.track_stock = { checked: false };
    assert.deepEqual(ui.shopPayloadFromForm(form), { backorders: "refuse", track_stock: false });
    form.elements.track_stock = { checked: true };
    assert.equal(ui.shopPayloadFromForm(form).track_stock, true);
});

test("track stock on the product section (PR-1982b)", () => {
    const html = ui.productSectionHTML({ track_stock: "off", shop: { track_stock: true } });
    assert.match(html, /<form data-stock-rules-form class="admin-form"><div class="admin-field admin-form-wide"><label>Track stock<select name="track_stock">/);
    // PR-2155: each rule and its hint share one grid cell.
    assert.equal((html.match(/<div class="admin-field[ "][^>]*><label>/g) || []).length, 5);
    assert.match(html, /Leave empty for no limit\. Does not apply to grouped products or bundles with dynamic stock\.<\/small><\/div>/);
    assert.match(html, /<option value="off" selected>Don't track stock/);
    assert.match(html, /data-stock-rules-shop-track>Track stock</);
    assert.match(html, /set it before you turn tracking back on/);
    assert.match(ui.productSectionHTML({ track_stock: "on" }), /<option value="on" selected>Track stock/);
    assert.match(ui.productSectionHTML({ track_stock: "bogus" }), /<select name="track_stock"><option value="" selected>Use shop setting/);
    assert.match(ui.productSectionHTML({ shop: { track_stock: false } }), /data-stock-rules-shop-track>Don't track stock</);
    for (const [raw, want] of [["off", "off"], ["on", "on"], ["", ""], ["x", ""]]) {
        assert.equal(ui.productPayloadFromForm(fakeForm({ backorders: "", backorder_limit: "", track_stock: raw })).payload.track_stock, want);
    }
});

test("in stock filter setting on the shop form (PR-1983c)", () => {
    assert.match(ui.shopFormHTML({}), /<select name="in_stock_filter"><option value="show" selected>/);
    assert.match(ui.shopFormHTML({ in_stock_filter: "on" }), /<option value="on" selected>Show, on until the shopper turns it off/);
    assert.match(ui.shopFormHTML({ in_stock_filter: "hide" }), /<option value="hide" selected>Hide/);
    assert.match(ui.shopFormHTML({ in_stock_filter: "bogus" }), /<option value="show" selected>/);
    for (const [v, want] of [["on", "on"], ["hide", "hide"], ["show", "show"], ["bogus", "show"]]) {
        assert.deepEqual(ui.shopPayloadFromForm(fakeForm({ backorders: "refuse", in_stock_filter: v })), { backorders: "refuse", in_stock_filter: want });
    }
});
