"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const gallery = require("../../../../themes/default/static/js/pdp-gallery.js");

const box = { w: 400, h: 500 };

test("stepIndex wraps at both ends", () => {
    assert.equal(gallery.stepIndex(0, -1, 3), 2);
    assert.equal(gallery.stepIndex(2, 1, 3), 0);
    assert.equal(gallery.stepIndex(1, 1, 3), 2);
    assert.equal(gallery.stepIndex(0, 1, 0), 0);
});

test("toggleZoom doubles at the clicked point and resets on the second click", () => {
    const zoomed = gallery.toggleZoom({ scale: 1, x: 0, y: 0 }, 100, 100, box);
    assert.deepEqual(zoomed, { scale: 2, x: -100, y: -100 });
    assert.deepEqual(gallery.toggleZoom(zoomed, 10, 10, box), { scale: 1, x: 0, y: 0 });
});

test("zoom near an edge keeps the image covering its box", () => {
    const corner = gallery.toggleZoom({ scale: 1, x: 0, y: 0 }, 0, 0, box);
    assert.deepEqual(corner, { scale: 2, x: 0, y: 0 });
    const far = gallery.toggleZoom({ scale: 1, x: 0, y: 0 }, 400, 500, box);
    assert.deepEqual(far, { scale: 2, x: -400, y: -500 });
});

test("clampView limits pan and scale", () => {
    assert.deepEqual(gallery.clampView({ scale: 2, x: 50, y: -900 }, box), { scale: 2, x: 0, y: -500 });
    assert.deepEqual(gallery.clampView({ scale: 9, x: 0, y: 0 }, box), { scale: 4, x: 0, y: 0 });
    assert.deepEqual(gallery.clampView({ scale: 0.5, x: -10, y: -10 }, box), { scale: 1, x: 0, y: 0 });
});

test("swipeDirection needs a long, mostly horizontal move", () => {
    assert.equal(gallery.swipeDirection(-80, 10), 1);
    assert.equal(gallery.swipeDirection(80, -10), -1);
    assert.equal(gallery.swipeDirection(-30, 0), 0);
    assert.equal(gallery.swipeDirection(-80, 120), 0);
});

test("pinchView scales by the finger distance around the midpoint", () => {
    const start = { scale: 1, x: 0, y: 0 };
    const mid = { x: 200, y: 250 };
    assert.deepEqual(gallery.pinchView(start, mid, 100, mid, 200, box), { scale: 2, x: -200, y: -250 });
    assert.deepEqual(gallery.pinchView(start, mid, 100, mid, 1000, box).scale, 4);
    assert.deepEqual(gallery.pinchView(start, mid, 100, mid, 50, box), { scale: 1, x: 0, y: 0 });
});

function fakeNode(attrs) {
    const listeners = {};
    return {
        attrs: Object.assign({}, attrs),
        listeners,
        getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
        setAttribute(name, value) { this.attrs[name] = String(value); },
        removeAttribute(name) { delete this.attrs[name]; },
        addEventListener(type, fn) { listeners[type] = fn; },
        querySelector() { return this.child || null; },
    };
}

test("thumbnail click switches the main image and the overlay link", () => {
    const mainImg = fakeNode({ src: "/a.jpg", alt: "Mouse" });
    const opener = fakeNode({ href: "/a-l.jpg" });
    const thumbs = [
        fakeNode({ href: "/a-l.jpg", "data-src": "/a.jpg", "data-zoom-src": "/a-l.jpg", "aria-current": "true" }),
        fakeNode({ href: "/b-l.jpg", "data-src": "/b.jpg", "data-zoom-src": "/b-l.jpg" }),
        fakeNode({ href: "/c-l.jpg", "data-src": "/c.jpg", "data-srcset": "/c-s.jpg 150w, /c.jpg 1600w", "data-sizes": "100vw", "data-zoom-src": "/c-l.jpg" }),
    ];
    const root = fakeNode({});
    root.querySelector = (sel) => (sel === "[data-pdp-gallery-open]" ? opener : sel === "[data-pdp-gallery-main]" ? mainImg : null);
    root.querySelectorAll = () => thumbs;
    // No <dialog> support: links keep their default action.
    const doc = { createElement: () => ({}) };
    const bound = gallery.bind(root, doc, {});
    assert.ok(bound);
    let prevented = false;
    thumbs[1].listeners.click({ preventDefault() { prevented = true; } });
    assert.ok(prevented);
    assert.equal(mainImg.attrs.src, "/b.jpg");
    assert.equal(opener.attrs.href, "/b-l.jpg");
    assert.equal(thumbs[1].attrs["aria-current"], "true");
    assert.equal(thumbs[0].attrs["aria-current"], undefined);
    assert.equal(opener.listeners.click, undefined, "without <dialog> the main link opens the file");
    assert.equal(gallery.bind(root, doc, {}), null, "binding twice is a no-op");
});

test("thumbnail click swaps srcset with the image (PR-1991)", () => {
    const mainImg = fakeNode({ src: "/a.jpg", srcset: "/a-s.jpg 150w, /a.jpg 1600w", sizes: "100vw" });
    const opener = fakeNode({ href: "/a-l.jpg" });
    const thumbs = [
        fakeNode({ "data-src": "/a.jpg", "data-srcset": "/a-s.jpg 150w, /a.jpg 1600w", "data-sizes": "100vw", "data-zoom-src": "/a-l.jpg" }),
        fakeNode({ "data-src": "/b.jpg", "data-srcset": "", "data-sizes": "", "data-zoom-src": "/b.jpg" }),
    ];
    const root = fakeNode({});
    root.querySelector = (sel) => (sel === "[data-pdp-gallery-open]" ? opener : sel === "[data-pdp-gallery-main]" ? mainImg : null);
    root.querySelectorAll = () => thumbs;
    gallery.bind(root, { createElement: () => ({}) }, {});
    thumbs[1].listeners.click({ preventDefault() {} });
    assert.equal(mainImg.attrs.src, "/b.jpg");
    assert.equal(mainImg.attrs.srcset, undefined, "an image without sizes drops the old srcset");
    thumbs[0].listeners.click({ preventDefault() {} });
    assert.equal(mainImg.attrs.srcset, "/a-s.jpg 150w, /a.jpg 1600w");
    assert.equal(mainImg.attrs.sizes, "100vw");
});
