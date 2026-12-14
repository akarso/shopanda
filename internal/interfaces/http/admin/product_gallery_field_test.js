"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/product_gallery_field.js");
    delete require.cache[resolved];
    return require(resolved);
}

test("fromAttributes keeps entries with a URL", () => {
    const g = load();
    assert.deepEqual(g.fromAttributes({
        gallery_images: [{ asset_id: "a1", url: " /m/a1.jpg " }, { url: "" }, null, { url: "/m/b.jpg" }],
    }), [{ asset_id: "a1", url: "/m/a1.jpg" }, { asset_id: "", url: "/m/b.jpg" }]);
    assert.deepEqual(g.fromAttributes({ gallery_images: "x" }), []);
    assert.deepEqual(g.fromAttributes(null), []);
});

test("add skips repeats, move swaps, remove drops", () => {
    const g = load();
    let list = g.add([], { id: "a1", url: "/m/a1.jpg" });
    list = g.add(list, { id: "a2", url: "/m/a2.jpg" });
    assert.equal(g.add(list, { id: "a1", url: "/m/a1.jpg" }), list);
    assert.equal(g.add(list, { id: "x" }), list);
    assert.deepEqual(g.move(list, 1, -1).map((i) => i.asset_id), ["a2", "a1"]);
    assert.equal(g.move(list, 0, -1), list);
    assert.deepEqual(g.remove(list, 0), [{ asset_id: "a2", url: "/m/a2.jpg" }]);
});

test("itemsHTML escapes URLs and disables impossible moves", () => {
    const g = load();
    const html = g.itemsHTML([{ asset_id: "a", url: '/m/"x".jpg' }, { asset_id: "b", url: "/m/b.jpg" }]);
    assert.ok(html.includes('src="/m/&quot;x&quot;.jpg"'));
    assert.ok(html.includes('data-gallery-move="-1" data-gallery-index="0" disabled'));
    assert.ok(html.includes('data-gallery-move="1" data-gallery-index="1" disabled'));
    assert.equal(g.itemsHTML([]), "<p>No extra images.</p>");
});

function fakeDoc() {
    const listeners = {};
    const host = { innerHTML: "", addEventListener(type, fn) { listeners.host = fn; } };
    const addBtn = { addEventListener(type, fn) { listeners.add = fn; } };
    return {
        listeners,
        host,
        getElementById(id) {
            return id === "product-gallery-items" ? host : id === "add-product-gallery-image" ? addBtn : null;
        },
    };
}

function button(attrs) {
    return { getAttribute(name) { return Object.prototype.hasOwnProperty.call(attrs, name) ? attrs[name] : null; } };
}

test("bind: an empty untouched gallery is not sent; changes are", () => {
    const g = load();
    const doc = fakeDoc();
    let pick = null;
    const field = g.bind(doc, [], { openPicker(cb) { pick = cb; } });
    assert.deepEqual(field.state(), { list: [], dirty: false });
    doc.listeners.add();
    pick({ id: "a1", url: "/m/a1.jpg" });
    assert.deepEqual(field.state(), { list: [{ asset_id: "a1", url: "/m/a1.jpg" }], dirty: true });
    assert.ok(doc.host.innerHTML.includes("/m/a1.jpg"));
    doc.listeners.host({ target: button({ "data-gallery-remove": "0" }) });
    assert.deepEqual(field.state(), { list: [], dirty: true }, "clearing the gallery must still be sent");
});

test("bind: a stored gallery is always sent so a save keeps it", () => {
    const g = load();
    const field = g.bind(fakeDoc(), [{ asset_id: "a", url: "/m/a.jpg" }], { openPicker() {} });
    assert.equal(field.state().dirty, true);
});
