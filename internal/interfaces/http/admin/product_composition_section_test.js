"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
require("./dist/admin_pager.js");
require("./dist/product_grid_picker.js");
const { installPickerDOM, waitFor } = require("./picker_fake_dom_helper.js");
const ui = require("./dist/product_composition_section.js");

function fakeEl(props) {
    const el = Object.assign({
        value: "",
        checked: false,
        disabled: false,
        listeners: {}
    }, props || {});
    el.addEventListener = function (type, fn) {
        el.listeners[type] = el.listeners[type] || [];
        el.listeners[type].push(fn);
    };
    el.dispatch = function (type) {
        (el.listeners[type] || []).forEach(function (fn) { fn(); });
    };
    return el;
}

function fakeRoot(map) {
    return {
        querySelector(sel) {
            return map[sel] || null;
        }
    };
}

test("modesFromProduct reads normalized and PascalCase fields", () => {
    assert.deepEqual(ui.modesFromProduct({
        pricingMode: "dynamic",
        stockMode: "fixed",
        explodeOrderLines: true
    }), {
        pricing_mode: "dynamic",
        stock_mode: "fixed",
        explode_order_lines: true
    });
    assert.deepEqual(ui.modesFromProduct({
        PricingMode: "dynamic",
        StockMode: "dynamic",
        ExplodeOrderLines: true
    }).explode_order_lines, true);
    assert.deepEqual(ui.modesFromProduct(null), {
        pricing_mode: "fixed",
        stock_mode: "fixed",
        explode_order_lines: false
    });
});

test("collectModes sends three fields only for bundle", () => {
    const pricing = fakeEl({ value: "dynamic" });
    const stock = fakeEl({ value: "dynamic" });
    const explode = fakeEl({ checked: true });
    const root = fakeRoot({
        "#product-bundle-pricing-mode": pricing,
        "#product-bundle-stock-mode": stock,
        "#product-bundle-explode-order-lines": explode
    });
    assert.equal(ui.collectModes(root, "simple"), null);
    assert.equal(ui.collectModes(root, "grouped"), null);
    assert.deepEqual(ui.collectModes(root, "bundle"), {
        pricing_mode: "dynamic",
        stock_mode: "dynamic",
        explode_order_lines: true
    });
});

test("explode checkbox is enabled only when both modes are dynamic", () => {
    const pricing = fakeEl({ value: "dynamic" });
    const stock = fakeEl({ value: "fixed" });
    const explode = fakeEl({ checked: true });
    ui.syncExplodeControl(pricing, stock, explode);
    assert.equal(explode.disabled, true);
    assert.equal(explode.checked, false);
    stock.value = "dynamic";
    ui.syncExplodeControl(pricing, stock, explode);
    assert.equal(explode.disabled, false);

    const root = fakeRoot({
        "#product-bundle-pricing-mode": pricing,
        "#product-bundle-stock-mode": stock,
        "#product-bundle-explode-order-lines": explode
    });
    explode.checked = true;
    ui.bindBundleModes(root);
    pricing.value = "fixed";
    pricing.dispatch("change");
    assert.equal(explode.checked, false);
    assert.equal(explode.disabled, true);
    assert.equal(ui.collectModes(root, "bundle").explode_order_lines, false);
});

test("assignment requests match the admin routes", () => {
    assert.deepEqual(ui.bundleAssignmentRequest("b1", "c1", true, "3", false), {
        method: "POST",
        path: "/admin/products/b1/bundle-components",
        body: { component_product_id: "c1", quantity: 3, required: false }
    });
    assert.deepEqual(ui.bundleAssignmentRequest("b1", "c1", false, "1", true), {
        method: "DELETE",
        path: "/admin/products/b1/bundle-components/c1",
        body: null
    });
    assert.deepEqual(ui.groupedAssignmentRequest("g1", "m1", true), {
        method: "POST",
        path: "/admin/products/g1/grouped-members",
        body: { member_product_id: "m1" }
    });
    const html = ui.renderBundleModesHTML({ pricing_mode: "fixed", stock_mode: "fixed", explode_order_lines: true });
    assert.match(html, /id="product-bundle-explode-order-lines"[^>]*disabled/);
    assert.doesNotMatch(html, /id="product-bundle-explode-order-lines" checked/);
    const createHTML = ui.renderBundleSectionHTML({ pricing_mode: "fixed", stock_mode: "fixed", explode_order_lines: false }, false);
    assert.match(createHTML, /Save the product to add bundle components/);
    assert.doesNotMatch(createHTML, /data-bundle-picker/);
    const editHTML = ui.renderBundleSectionHTML({ pricing_mode: "dynamic", stock_mode: "dynamic", explode_order_lines: true }, true);
    assert.match(editHTML, /data-bundle-picker/);
    assert.match(ui.renderGroupedSectionHTML(false), /Save the product to add grouped members/);
});

test("product save callback starts the picker for the submitted type", () => {
    const fs = require("fs");
    const path = require("path");
    const src = fs.readFileSync(path.join(__dirname, "dist/admin.js"), "utf8");
    const start = src.indexOf('form.addEventListener("submit"');
    const end = src.indexOf("function productTypeSectionsAPI", start);
    assert.ok(start >= 0 && end > start, "product form submit handler should be present");
    const chunk = src.slice(start, end);
    assert.match(chunk, /var savedType = payload && payload\.type \? String\(payload\.type\) : "simple"/);
    assert.match(chunk, /bindCompositionPicker\(typeSectionsHost, productID, savedType\)/);
    assert.doesNotMatch(chunk, /form\.elements\.type/);
});

test("chosen tables keep the bundle editors; read-only has no grid (PR-1947)", () => {
    const bundle = ui.renderBundleChosenHTML([
        { component_product_id: "c1", name: "<b>Child</b>", slug: "child", type: "simple", quantity: 2, required: false }
    ], true);
    assert.match(bundle, /data-bundle-qty="c1" value="2" aria-label="Quantity of &lt;b&gt;Child&lt;\/b&gt;">/);
    assert.match(bundle, /data-bundle-required="c1" aria-label="&lt;b&gt;Child&lt;\/b&gt; is required">/);
    assert.match(bundle, /data-bundle-remove="c1">Remove/);
    const readOnly = ui.renderBundleChosenHTML([{ component_product_id: "c1", quantity: 1 }], false);
    assert.match(readOnly, /data-bundle-qty="c1" value="1" aria-label="Quantity of c1" disabled>/);
    assert.match(readOnly, /data-bundle-required="c1" aria-label="c1 is required" checked disabled>/);
    assert.doesNotMatch(readOnly, /data-bundle-remove/);
    assert.match(ui.renderBundleChosenHTML([], true), /No components yet/);

    const grouped = ui.renderGroupedChosenHTML([{ member_product_id: "m1", name: "Member", type: "virtual" }], true);
    assert.match(grouped, /data-grouped-remove="m1">Remove/);
    assert.doesNotMatch(grouped, /data-bundle-qty/);
    assert.doesNotMatch(ui.renderGroupedChosenHTML([{ member_product_id: "m1" }], false), /data-grouped-remove/);

    assert.match(ui.renderBundlePickerBody(true), /<h4>Add components<\/h4>.*data-bundle-grid/);
    assert.doesNotMatch(ui.renderBundlePickerBody(false), /data-bundle-grid/);
    assert.match(ui.renderBundlePickerBody(false), /cannot change them without products write access/);
    assert.match(ui.renderGroupedPickerBody(true), /<h4>Add members<\/h4>.*data-grouped-grid/);
    assert.equal(ui.LEAF_TYPE_FILTER, "simple,virtual,downloadable");
});

// fakeCatalog answers the picker's requests: the chosen list at listPath
// (rows under rowsKey), the product grid, and saves.
function fakeCatalog(listPath, rowsKey, rows, products) {
    const calls = [];
    const fake = {
        calls,
        rows,
        products,
        saveError: null,
        api: async function (url, options) {
            const method = options && options.method ? options.method : "GET";
            calls.push({ method, url: String(url), body: options && options.body ? JSON.parse(options.body) : null });
            if (method !== "GET") {
                return fake.saveError ? { error: { message: fake.saveError } } : { data: {} };
            }
            if (String(url) === listPath) {
                return { data: { [rowsKey]: fake.rows } };
            }
            return { data: { products: fake.products, total: fake.products.length } };
        }
    };
    return fake;
}

function pickerRoot(attr) {
    installPickerDOM();
    const root = document.createElement("div");
    const host = document.createElement("div");
    host.setAttribute(attr, "");
    root.appendChild(host);
    return { root, host };
}

function msgText(host, kind) {
    const msg = host.querySelector("[data-" + kind + "-msg]");
    return msg ? msg.innerHTML : "";
}

test("bundle picker: grid limited to leaf types, components marked, add with qty 1 required", async () => {
    const { root, host } = pickerRoot("data-bundle-picker");
    const cat = fakeCatalog("/admin/products/parent/bundle-components", "components",
        [{ component_product_id: "c1", name: "Child", slug: "child", type: "simple", quantity: 2, required: true }],
        [{ ID: "c1", Name: "Child", Type: "simple" }, { ID: "c2", Name: "Other", Type: "virtual" }]);
    ui.bindBundlePicker(root, { productID: "parent", api: cat.api, canWrite: true });
    const row2 = await waitFor(() => host.querySelector('[data-grid-row="c2"]'));
    assert.ok(row2, "grid rendered");
    const gridCall = cat.calls.find((c) => c.url.indexOf("/admin/products?") === 0);
    assert.equal(new URL(gridCall.url, "http://x").searchParams.get("type"), "simple,virtual,downloadable");
    const row1 = host.querySelector('[data-grid-row="c1"]');
    assert.equal(row1.disabled, true, "component already added cannot be ticked");
    assert.ok(host.querySelector("[data-grid-marked]"), "component marked in the grid");
    assert.ok(host.querySelector('[data-bundle-qty="c1"]'), "chosen row keeps its editor");

    row2.checked = true;
    row2.dispatchEvent({ type: "change" });
    cat.rows = cat.rows.concat([{ component_product_id: "c2", name: "Other", type: "virtual", quantity: 1, required: true }]);
    host.querySelector("[data-grid-action]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => msgText(host, "bundle").indexOf("Added 1 component.") >= 0));
    const post = cat.calls.find((c) => c.method === "POST");
    assert.equal(post.url, "/admin/products/parent/bundle-components");
    assert.deepEqual(post.body, { component_product_id: "c2", quantity: 1, required: true });
    assert.equal(host.querySelector('[data-grid-row="c2"]').disabled, true, "new component marked after reload");
    assert.ok(host.querySelector('[data-bundle-qty="c2"]'), "new component in the table");
});

test("bundle qty and required save at once; Remove deletes the component", async () => {
    const { root, host } = pickerRoot("data-bundle-picker");
    const cat = fakeCatalog("/admin/products/parent/bundle-components", "components",
        [{ component_product_id: "c1", name: "Child", type: "simple", quantity: 2, required: true }], []);
    ui.bindBundlePicker(root, { productID: "parent", api: cat.api, canWrite: true });
    const qty = await waitFor(() => host.querySelector('[data-bundle-qty="c1"]'));
    qty.value = "3";
    qty.dispatchEvent({ type: "change" });
    assert.ok(await waitFor(() => msgText(host, "bundle").indexOf("Component saved") >= 0));
    const req = host.querySelector('[data-bundle-required="c1"]');
    req.checked = false;
    req.dispatchEvent({ type: "change" });
    await waitFor(() => cat.calls.filter((c) => c.method === "POST").length === 2);
    const posts = cat.calls.filter((c) => c.method === "POST").map((c) => c.body);
    assert.deepEqual(posts, [
        { component_product_id: "c1", quantity: 3, required: true },
        { component_product_id: "c1", quantity: 3, required: false }
    ]);
    cat.rows = [];
    host.querySelector('[data-bundle-remove="c1"]').dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => msgText(host, "bundle").indexOf("Component removed") >= 0));
    assert.ok(cat.calls.some((c) => c.method === "DELETE" && c.url === "/admin/products/parent/bundle-components/c1"));
    assert.match(host.querySelector("[data-bundle-chosen]").innerHTML, /No components yet/);
});

test("grouped picker: a refused add shows the reason and stays selected", async () => {
    const { root, host } = pickerRoot("data-grouped-picker");
    const cat = fakeCatalog("/admin/products/parent/grouped-members", "members",
        [{ member_product_id: "m1", name: "Member", type: "simple" }],
        [{ ID: "m1", Name: "Member", Type: "simple" }, { ID: "m2", Name: "Other", Type: "simple" }]);
    cat.saveError = "member is not a leaf";
    ui.bindGroupedPicker(root, { productID: "parent", api: cat.api, canWrite: true });
    const row2 = await waitFor(() => host.querySelector('[data-grid-row="m2"]'));
    const gridCall = cat.calls.find((c) => c.url.indexOf("/admin/products?") === 0);
    assert.equal(new URL(gridCall.url, "http://x").searchParams.get("type"), "simple,virtual,downloadable");
    assert.equal(host.querySelector('[data-grid-row="m1"]').disabled, true);
    row2.checked = true;
    row2.dispatchEvent({ type: "change" });
    host.querySelector("[data-grid-action]").dispatchEvent({ type: "click" });
    assert.ok(await waitFor(() => msgText(host, "grouped").indexOf("member is not a leaf") >= 0));
    assert.match(msgText(host, "grouped"), /role="alert">Added 0 members\. 1 could not be added and stay selected\./);
    assert.deepEqual(cat.calls.find((c) => c.method === "POST").body, { member_product_id: "m2" });
    assert.equal(host.querySelector('[data-grid-row="m2"]').checked, true, "refused product stays ticked");
});

test("read-only picker lists the chosen rows without a grid or product requests", async () => {
    const { root, host } = pickerRoot("data-grouped-picker");
    const cat = fakeCatalog("/admin/products/parent/grouped-members", "members",
        [{ member_product_id: "m1", name: "Member", type: "simple" }], []);
    ui.bindGroupedPicker(root, { productID: "parent", api: cat.api, canWrite: false });
    assert.ok(await waitFor(() => /Member/.test(host.querySelector("[data-grouped-chosen]").innerHTML)));
    await new Promise((r) => setImmediate(r));
    assert.equal(host.querySelector("[data-grouped-grid]"), null);
    assert.equal(host.querySelector("[data-grouped-remove]"), null);
    assert.deepEqual(cat.calls.map((c) => c.url), ["/admin/products/parent/grouped-members"]);
    assert.equal(ui.bindGroupedPicker(root, { productID: "parent", api: cat.api, canWrite: false }), null, "binds once");
});
