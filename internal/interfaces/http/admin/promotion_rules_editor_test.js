const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/promotion_rules_editor.js");
    delete require.cache[resolved];
    return require(resolved);
}

const ctx = {
    allowLines: true,
    types: [
        { id: "cart_subtotal", label: "Cart subtotal", scope: "cart", operand: "money", operators: ["gte", "lt", "between"] },
        { id: "weekday", label: "Day of the week", scope: "cart", operand: "weekday", operators: ["in", "not_in"] },
        { id: "product_category", label: "Product category", scope: "line", operand: "category", operators: ["in", "not_in"] },
        { id: "product_attribute", label: "Product attribute", scope: "line", operand: "text", key_label: "Attribute code",
            operators: ["eq", "contains", "in", "gt", "between"] },
        { id: "customer_signed_in", label: "Customer is signed in", scope: "cart", operand: "bool", operators: ["eq"] }
    ],
    operators: [{ id: "gte", label: "at least" }, { id: "in", label: "is one of" }],
    lookups: { categories: [{ value: "c1", label: "Shoes" }], attributes: [{ value: "color", label: "Color (color)" }] }
};

test("guided conditions map to the same rules", () => {
    const r = load();
    assert.deepEqual(r.fromGuided("always", 0, "").conditions, r.emptyGroup());
    const cart = r.fromGuided("min_cart_total", 5000, "EUR");
    assert.deepEqual(cart.conditions.conditions, [{ type: "cart_subtotal", operator: "gte", value: 5000, currency: "EUR" }]);
    assert.equal(cart.applyTo, null);
    const qty = r.fromGuided("min_quantity", 3, "");
    assert.deepEqual(qty.conditions.conditions, []);
    assert.deepEqual(qty.applyTo.conditions, [{ type: "line_quantity", operator: "gte", value: 3 }]);
});

test("stored tree and apply_to are read back", () => {
    const r = load();
    const tree = { type: "combine", aggregator: "any", value: false, conditions: [] };
    const filter = { type: "combine", conditions: [{ type: "product", operator: "in", value: ["p1"] }] };
    const out = r.fromStored(tree, { type: "percentage", percentage: 5, apply_to: filter });
    assert.deepEqual(out.conditions, tree);
    assert.deepEqual(out.applyTo, filter);
    const legacy = r.fromStored({ type: "min_quantity", value: 2 }, { type: "percentage", percentage: 5 });
    assert.equal(legacy.applyTo.conditions[0].type, "line_quantity");
});

test("add, nest, change and remove nodes by path", () => {
    const r = load();
    let t = r.emptyGroup();
    t = r.addChild(t, [], r.newCondition(ctx.types[0], "PLN"));
    t = r.addChild(t, [], r.newLinesNode());
    t = r.addChild(t, [1], r.newCondition(ctx.types[2], ""));
    assert.equal(t.conditions[0].currency, "PLN");
    assert.equal(t.conditions[0].operator, "gte");
    assert.equal(r.newCondition(ctx.types[3], "").operator, "eq");
    assert.equal(r.nodeAt(t, [1, 0]).type, "product_category");
    t = r.applyChange(t, [0], "operator", "between", null, ctx);
    assert.deepEqual(t.conditions[0].value, [0, 0]);
    t = r.applyChange(t, [0], "value", null, ["12,5", "100"], ctx);
    assert.deepEqual(t.conditions[0].value, [12.5, 100]);
    t = r.applyChange(t, [1], "count", "3", null, ctx);
    t = r.applyChange(t, [1], "value", "false", null, ctx);
    assert.equal(t.conditions[1].count, 3);
    assert.equal(t.conditions[1].value, false);
    t = r.removeAt(t, [1, 0]);
    assert.deepEqual(t.conditions[1].conditions, []);
    t = r.removeAt(t, [0]);
    assert.equal(t.conditions[0].type, "cart_lines");
});

test("values from inputs follow operand and operator", () => {
    const r = load();
    assert.deepEqual(r.valueFromParts("text", "in", ["red, blue ,", "green"]), ["red", "blue", "green"]);
    assert.deepEqual(r.valueFromParts("currency", "in", ["eur, pln"]), ["EUR", "PLN"]);
    assert.equal(r.valueFromParts("text", "gt", ["41,5"]), 41.5);
    assert.equal(r.valueFromParts("text", "eq", [" Red "]), "Red");
    assert.equal(r.valueFromParts("bool", "eq", ["false"]), false);
    assert.deepEqual(r.valueFromParts("weekday", "in", ["sat", "sun"]), ["sat", "sun"]);
    assert.equal(r.valueFromParts("number", "gte", ["abc"]), "abc");
    assert.deepEqual(r.coerceValue("text", "in", "red"), ["red"]);
    assert.equal(r.coerceValue("text", "eq", ["red", "blue"]), "red");
});

test("apply_to is added to and removed from actions", () => {
    const r = load();
    const filter = r.emptyGroup();
    assert.deepEqual(r.actionsWithApplyTo({ type: "percentage", percentage: 5 }, filter).apply_to, filter);
    assert.equal(r.actionsWithApplyTo({ type: "percentage", apply_to: filter }, null).apply_to, undefined);
});

test("render shows controls per operand without inline handlers", () => {
    const r = load();
    let t = r.emptyGroup();
    for (const def of ctx.types) {
        t = r.addChild(t, [], r.newCondition(def, "EUR"));
    }
    t = r.addChild(t, [], r.newLinesNode());
    t = r.addChild(t, [5], r.emptyGroup());
    const html = r.renderEditor(t, ctx);
    assert.match(html, /data-path="0"/);
    assert.match(html, /type="checkbox" data-field="value" value="sat"/);
    assert.match(html, /<select multiple data-field="value"[^>]*>.*Shoes/);
    assert.match(html, /<select data-field="key"[^>]*>.*Color \(color\)/);
    assert.match(html, /data-field="currency"[^>]*value="EUR"/);
    assert.match(html, /data-field="measure"/);
    assert.match(html, /data-path="5\.0"/);
    assert.doesNotMatch(html, /\son[a-z]+=/);
    // No "cart lines" option inside a cart_lines node, nor when not allowed.
    let inner = html.slice(html.indexOf('data-path="5"'));
    inner = inner.slice(0, inner.lastIndexOf('<div class="promo-rule-add">'));
    assert.doesNotMatch(inner, /group:cart_lines/);
    assert.doesNotMatch(r.renderEditor(r.emptyGroup(), Object.assign({}, ctx, { allowLines: false })), /group:cart_lines/);
});

test("unknown condition types stay and can be removed", () => {
    const r = load();
    const t = { type: "combine", conditions: [{ type: "gone.plugin", operator: "eq", value: 1 }] };
    assert.match(r.renderEditor(t, ctx), /Unknown condition “gone\.plugin”/);
});

test("escapes labels and values", () => {
    const r = load();
    const t = r.addChild(r.emptyGroup(), [], { type: "product_attribute", key: "x\"><b>", operator: "eq", value: "<i>" });
    const html = r.renderEditor(t, ctx);
    assert.doesNotMatch(html, /<i>|<b>/);
});

// ── PR-2112b: product values from the server search ──────────────────────

const productType = { id: "product", label: "Product", scope: "line", operand: "product", operators: ["in", "not_in"] };
const searchCtx = Object.assign({}, ctx, {
    types: ctx.types.concat([productType]),
    productLabels: { p1: "Red <Boot>" },
    createProductSearch: () => ({ set() {}, results: () => [], status: () => "", error: () => "" })
});

test("productIDs collects product values from nested trees only", () => {
    const r = load();
    let t = r.addChild(r.emptyGroup(), [], { type: "product", operator: "in", value: ["p1", "p2"] });
    t = r.addChild(t, [], r.newLinesNode());
    t = r.addChild(t, [1], { type: "product", operator: "not_in", value: ["p2", "p3"] });
    t = r.addChild(t, [], { type: "product_category", operator: "in", value: ["c1"] });
    assert.deepEqual(r.productIDs([t, null, r.emptyGroup()], searchCtx), ["p1", "p2", "p3"]);
});

test("addProduct and removeProduct keep a list without duplicates", () => {
    const r = load();
    let t = r.addChild(r.emptyGroup(), [], { type: "product", operator: "in", value: ["p1"] });
    t = r.addProduct(t, [0], "p2");
    t = r.addProduct(t, [0], "p2");
    t = r.addProduct(t, [0], "");
    assert.deepEqual(t.conditions[0].value, ["p1", "p2"]);
    t = r.removeProduct(t, [0], "p1");
    assert.deepEqual(t.conditions[0].value, ["p2"]);
});

test("a product condition shows chosen names and a search box, not a preloaded list", () => {
    const r = load();
    const t = r.addChild(r.emptyGroup(), [], { type: "product", operator: "in", value: ["p1", "gone"] });
    const html = r.renderEditor(t, searchCtx);
    assert.match(html, /Red &lt;Boot&gt;/);
    assert.match(html, /data-act="product-remove" data-product-id="p1"/);
    assert.match(html, /<span>gone<\/span>/, "an unknown id is shown as the id");
    assert.match(html, /type="search" data-field="product-search"/);
    assert.match(html, /data-product-results/);
    assert.doesNotMatch(html, /<select multiple data-field="value"[^>]*aria-label="Product value"/);
    const empty = r.renderEditor(r.addChild(r.emptyGroup(), [], { type: "product", operator: "in", value: [] }), searchCtx);
    assert.match(empty, /No products chosen\./);
    // Without a search (e.g. no product access) the id list input stays.
    const plain = r.renderEditor(t, Object.assign({}, searchCtx, { createProductSearch: null }));
    assert.match(plain, /type="text" data-field="value"[^>]*value="p1, gone"/);
});

test("productResultsHTML shows status, skips chosen and escapes", () => {
    const r = load();
    const fake = (status, results, error) => ({ status: () => status, results: () => results, error: () => error || "" });
    assert.match(r.productResultsHTML(fake("searching", []), "0", []), /role="status">Searching…/);
    assert.match(r.productResultsHTML(fake("none", []), "0", []), /No products match\./);
    assert.match(r.productResultsHTML(fake("error", [], "boom <x>"), "0", []), /role="alert">boom &lt;x&gt;/);
    assert.equal(r.productResultsHTML(fake("", []), "0", []), "");
    const rows = Array.from({ length: 30 }, (_, i) => ({ id: "p" + i, name: "N<" + i + ">", slug: "n" + i }));
    const html = r.productResultsHTML(fake("", rows), "0", ["p0"]);
    assert.doesNotMatch(html, /data-product-id="p0"/);
    assert.match(html, /data-act="product-add" data-product-id="p1" data-product-label="N&lt;1&gt;"/);
    assert.equal((html.match(/data-act="product-add"/g) || []).length, 20);
    assert.match(r.productResultsHTML(fake("", [rows[0]]), "0", ["p0"]), /All matches are already chosen\./);
});

test("admin.js searches products for rules instead of preloading 100", () => {
    const fs = require("node:fs");
    const path = require("node:path");
    const admin = fs.readFileSync(path.join(__dirname, "dist", "admin.js"), "utf8");
    const loader = admin.slice(admin.indexOf("function loadPromotionRuleContext("), admin.indexOf("function setPromotionRulesState("));
    assert.doesNotMatch(loader, /\/admin\/products\?/);
    assert.match(admin, /createProductSearch: function \(onChange\) \{\s*return ShopandaProductRelationsSection\.createSearch\(\{ api: api, onChange: onChange \}\);/);
    assert.match(admin, /ShopandaPromoRules\.productIDs\(/);
});

// PR-2216: weekday boxes start on the shop's first day; stored values keep
// the mon…sun order whatever the display order.
test("weekday boxes follow the first day of the week", () => {
    const r = load();
    assert.deepEqual(r.weekdayOrder("sunday"), ["sun", "mon", "tue", "wed", "thu", "fri", "sat"]);
    assert.deepEqual(r.weekdayOrder("saturday"), ["sat", "sun", "mon", "tue", "wed", "thu", "fri"]);
    assert.deepEqual(r.weekdayOrder("monday"), ["mon", "tue", "wed", "thu", "fri", "sat", "sun"]);
    assert.deepEqual(r.weekdayOrder(""), ["mon", "tue", "wed", "thu", "fri", "sat", "sun"]);
    assert.deepEqual(r.weekdayOrder("friday"), ["mon", "tue", "wed", "thu", "fri", "sat", "sun"]);

    const tree = r.emptyGroup();
    tree.conditions.push({ type: "weekday", operator: "in", value: ["sun"] });
    const days = (html) => (html.match(/data-field="value" value="(\w+)"/g) || []).map((m) => m.slice(26, -1));
    assert.deepEqual(days(r.renderEditor(tree, ctx)), ["mon", "tue", "wed", "thu", "fri", "sat", "sun"]);
    const sunFirst = r.renderEditor(tree, Object.assign({}, ctx, { firstDayOfWeek: "sunday" }));
    assert.deepEqual(days(sunFirst), ["sun", "mon", "tue", "wed", "thu", "fri", "sat"]);
    assert.match(sunFirst, /value="sun" checked> Sun/);

    assert.deepEqual(r.valueFromParts("weekday", "in", ["sun", "mon", "sat"]), ["mon", "sat", "sun"]);
});
