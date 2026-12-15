// Product gallery (PR-1990). Thumbnails switch the main image; the main image
// opens an overlay (modal <dialog>) with prev/next, arrow keys, swipe, and
// zoom: click or tap toggles 2x, drag pans while zoomed, pinch zooms on touch.
// Without JS (or without <dialog>) every link opens the image file itself.
(function (factory) {
    var api = factory();
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    if (typeof document !== "undefined" && typeof window !== "undefined") {
        api.bindAll(document, window);
    }
})(function () {
    "use strict";
    // t is the page's text for msgid (i18n.js, PR-2236), else the msgid.
    function t(msgid, values) {
        return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
    }

    var ZOOM_SCALE = 2;
    var MAX_SCALE = 4;
    var DRAG_SLOP = 6;
    var SWIPE_MIN = 50;

    function clamp(value, lo, hi) {
        return Math.min(hi, Math.max(lo, value));
    }

    // stepIndex moves through count images and wraps at both ends.
    function stepIndex(index, delta, count) {
        if (count < 1) {
            return 0;
        }
        return (((index + delta) % count) + count) % count;
    }

    // A view is {scale, x, y}: the image is drawn with transform-origin 0 0 as
    // translate(x, y) scale(scale), so a point p of the image box shows at
    // x + scale * p. clampView keeps the zoomed image covering its own box.
    function clampView(view, box) {
        var scale = clamp(view.scale, 1, MAX_SCALE);
        return {
            scale: scale,
            x: clamp(view.x, box.w * (1 - scale), 0),
            y: clamp(view.y, box.h * (1 - scale), 0)
        };
    }

    // zoomAt changes the scale and keeps the box point (px, py) where it is.
    function zoomAt(view, px, py, scale, box) {
        var next = clamp(scale, 1, MAX_SCALE);
        var lx = (px - view.x) / view.scale;
        var ly = (py - view.y) / view.scale;
        return clampView({ scale: next, x: px - next * lx, y: py - next * ly }, box);
    }

    // toggleZoom is the click/tap action: 2x at the point, or back to 1x.
    function toggleZoom(view, px, py, box) {
        if (view.scale > 1) {
            return { scale: 1, x: 0, y: 0 };
        }
        return zoomAt(view, px, py, ZOOM_SCALE, box);
    }

    // swipeDirection is +1 (next) for a left swipe, -1 for a right swipe,
    // 0 when the move is short or mostly vertical.
    function swipeDirection(dx, dy) {
        if (Math.abs(dx) < SWIPE_MIN || Math.abs(dx) <= Math.abs(dy)) {
            return 0;
        }
        return dx < 0 ? 1 : -1;
    }

    function distance(a, b) {
        return Math.sqrt((a.x - b.x) * (a.x - b.x) + (a.y - b.y) * (a.y - b.y));
    }

    function midpoint(a, b) {
        return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
    }

    // pinchView is the view during a two-finger gesture that started at
    // start: scaled by the finger distance ratio around the start midpoint,
    // then moved with the midpoint.
    function pinchView(start, startMid, startDist, mid, dist, box) {
        if (startDist <= 0) {
            return start;
        }
        var zoomed = zoomAt(start, startMid.x, startMid.y, start.scale * (dist / startDist), box);
        return clampView({ scale: zoomed.scale, x: zoomed.x + (mid.x - startMid.x), y: zoomed.y + (mid.y - startMid.y) }, box);
    }

    function el(doc, tag, className, text) {
        var node = doc.createElement(tag);
        if (className) {
            node.className = className;
        }
        if (text) {
            node.textContent = text;
        }
        return node;
    }

    function button(doc, className, label, glyph) {
        var node = el(doc, "button", className, glyph);
        node.type = "button";
        node.setAttribute("aria-label", label);
        return node;
    }

    function readImages(root, opener, mainImg) {
        var thumbs = root.querySelectorAll("[data-pdp-gallery-thumb]");
        var images = [];
        for (var i = 0; i < thumbs.length; i++) {
            var thumbImg = thumbs[i].querySelector("img");
            images.push({
                src: thumbs[i].getAttribute("data-src"),
                srcset: thumbs[i].getAttribute("data-srcset") || "",
                sizes: thumbs[i].getAttribute("data-sizes") || "",
                zoom: thumbs[i].getAttribute("data-zoom-src") || thumbs[i].getAttribute("href"),
                alt: thumbImg ? thumbImg.getAttribute("alt") : "",
                thumb: thumbs[i]
            });
        }
        if (!images.length) {
            images.push({ src: mainImg.getAttribute("src"), srcset: null, sizes: null, zoom: opener.getAttribute("href"), alt: mainImg.getAttribute("alt"), thumb: null });
        }
        return images;
    }

    function bind(root, doc, win) {
        var opener = root.querySelector("[data-pdp-gallery-open]");
        var mainImg = root.querySelector("[data-pdp-gallery-main]");
        if (!opener || !mainImg || root.getAttribute("data-pdp-gallery-bound") === "1") {
            return null;
        }
        root.setAttribute("data-pdp-gallery-bound", "1");
        var images = readImages(root, opener, mainImg);
        var current = 0;

        function select(index) {
            current = stepIndex(index, 0, images.length);
            var image = images[current];
            // srcset wins over src, so it must change with the image (PR-1991).
            if (image.srcset) {
                mainImg.setAttribute("srcset", image.srcset);
                mainImg.setAttribute("sizes", image.sizes);
            } else if (image.srcset === "") {
                mainImg.removeAttribute("srcset");
                mainImg.removeAttribute("sizes");
            }
            mainImg.setAttribute("src", image.src);
            opener.setAttribute("href", image.zoom);
            for (var i = 0; i < images.length; i++) {
                if (!images[i].thumb) {
                    continue;
                }
                if (i === current) {
                    images[i].thumb.setAttribute("aria-current", "true");
                } else {
                    images[i].thumb.removeAttribute("aria-current");
                }
            }
        }

        images.forEach(function (image, index) {
            if (!image.thumb) {
                return;
            }
            image.thumb.addEventListener("click", function (event) {
                event.preventDefault();
                select(index);
            });
        });

        var probe = doc.createElement("dialog");
        if (typeof probe.showModal !== "function") {
            return { select: select };
        }

        var lightbox = null;
        opener.addEventListener("click", function (event) {
            event.preventDefault();
            if (!lightbox) {
                lightbox = createLightbox(doc, win, images, opener, select);
            }
            lightbox.open(current);
        });
        return { select: select };
    }

    function createLightbox(doc, win, images, opener, onShow) {
        var dialog = el(doc, "dialog", "pdp-lightbox");
        dialog.setAttribute("aria-label", t("Product images"));
        var count = el(doc, "p", "pdp-lightbox__count");
        count.setAttribute("aria-live", "polite");
        var close = button(doc, "pdp-lightbox__close", t("Close"), "×");
        var prev = button(doc, "pdp-lightbox__nav pdp-lightbox__nav--prev", t("Previous image"), "‹");
        var next = button(doc, "pdp-lightbox__nav pdp-lightbox__nav--next", t("Next image"), "›");
        var stage = el(doc, "div", "pdp-lightbox__stage");
        var img = el(doc, "img", "pdp-lightbox__img");
        img.setAttribute("draggable", "false");
        img.setAttribute("alt", "");
        var hint = el(doc, "p", "pdp-lightbox__hint", t("Click or tap the image to zoom. Drag to move."));
        stage.appendChild(img);
        dialog.appendChild(count);
        dialog.appendChild(close);
        dialog.appendChild(stage);
        if (images.length > 1) {
            dialog.appendChild(prev);
            dialog.appendChild(next);
        }
        dialog.appendChild(hint);
        doc.body.appendChild(dialog);

        var index = 0;
        var view = { scale: 1, x: 0, y: 0 };
        var pointers = {};
        var gesture = null;
        var downOnImage = false; // pointer capture retargets pointerup to the stage

        function box() {
            return { w: img.offsetWidth || 1, h: img.offsetHeight || 1 };
        }

        // origin is the untransformed top-left of the image on screen.
        function origin() {
            var rect = img.getBoundingClientRect();
            return { x: rect.left - view.x, y: rect.top - view.y };
        }

        function apply(nextView) {
            view = nextView;
            img.style.transform = "translate(" + view.x + "px, " + view.y + "px) scale(" + view.scale + ")";
            dialog.classList.toggle("pdp-lightbox--zoomed", view.scale > 1);
        }

        function show(i) {
            index = stepIndex(i, 0, images.length);
            apply({ scale: 1, x: 0, y: 0 });
            img.setAttribute("src", images[index].zoom);
            img.setAttribute("alt", images[index].alt || "");
            count.textContent = (index + 1) + " / " + images.length;
            onShow(index);
        }

        function focusables() {
            return [close, prev, next].filter(function (node) {
                return node.parentNode === dialog;
            });
        }

        close.addEventListener("click", function () {
            dialog.close();
        });
        prev.addEventListener("click", function () {
            show(index - 1);
        });
        next.addEventListener("click", function () {
            show(index + 1);
        });
        dialog.addEventListener("close", function () {
            apply({ scale: 1, x: 0, y: 0 });
            pointers = {};
            gesture = null;
            opener.focus();
        });
        dialog.addEventListener("keydown", function (event) {
            if (event.key === "ArrowLeft") {
                event.preventDefault();
                show(index - 1);
            } else if (event.key === "ArrowRight") {
                event.preventDefault();
                show(index + 1);
            } else if (event.key === "+" || event.key === "=") {
                event.preventDefault();
                apply(zoomAt(view, box().w / 2, box().h / 2, view.scale * ZOOM_SCALE, box()));
            } else if (event.key === "-") {
                event.preventDefault();
                apply(zoomAt(view, box().w / 2, box().h / 2, view.scale / ZOOM_SCALE, box()));
            } else if (event.key === "Tab") {
                var list = focusables();
                var at = list.indexOf(doc.activeElement);
                event.preventDefault();
                list[stepIndex(at < 0 ? 0 : at, event.shiftKey ? -1 : 1, list.length)].focus();
            }
        });

        function point(event) {
            return { x: event.clientX, y: event.clientY };
        }

        function activePoints() {
            return Object.keys(pointers).map(function (id) {
                return pointers[id];
            });
        }

        function startGesture() {
            var pts = activePoints();
            var o = origin();
            if (pts.length >= 2) {
                var mid = midpoint(pts[0], pts[1]);
                gesture = { kind: "pinch", origin: o, view: view, mid: { x: mid.x - o.x, y: mid.y - o.y }, dist: distance(pts[0], pts[1]), moved: true };
            } else if (pts.length === 1) {
                gesture = { kind: "one", origin: o, view: view, start: pts[0], moved: gesture ? gesture.moved : false };
            } else {
                gesture = null;
            }
        }

        stage.addEventListener("pointerdown", function (event) {
            if (event.pointerType === "mouse" && event.button !== 0) {
                return;
            }
            event.preventDefault();
            if (stage.setPointerCapture) {
                stage.setPointerCapture(event.pointerId);
            }
            if (!activePoints().length) {
                gesture = null;
                downOnImage = event.target === img;
            }
            pointers[event.pointerId] = point(event);
            startGesture();
        });

        stage.addEventListener("pointermove", function (event) {
            if (!pointers[event.pointerId] || !gesture) {
                return;
            }
            pointers[event.pointerId] = point(event);
            var pts = activePoints();
            if (gesture.kind === "pinch" && pts.length >= 2) {
                var mid = midpoint(pts[0], pts[1]);
                apply(pinchView(gesture.view, gesture.mid, gesture.dist,
                    { x: mid.x - gesture.origin.x, y: mid.y - gesture.origin.y }, distance(pts[0], pts[1]), box()));
                return;
            }
            if (gesture.kind !== "one") {
                return;
            }
            var dx = pts[0].x - gesture.start.x;
            var dy = pts[0].y - gesture.start.y;
            if (Math.abs(dx) > DRAG_SLOP || Math.abs(dy) > DRAG_SLOP) {
                gesture.moved = true;
            }
            if (gesture.moved && gesture.view.scale > 1) {
                apply(clampView({ scale: gesture.view.scale, x: gesture.view.x + dx, y: gesture.view.y + dy }, box()));
            }
        });

        function endPointer(event, cancelled) {
            if (!pointers[event.pointerId]) {
                return;
            }
            var last = pointers[event.pointerId];
            delete pointers[event.pointerId];
            if (activePoints().length) {
                // One finger left after a pinch: keep panning from here, no tap.
                startGesture();
                gesture.moved = true;
                return;
            }
            var g = gesture;
            gesture = null;
            if (cancelled || !g || g.kind !== "one") {
                return;
            }
            if (!g.moved) {
                if (downOnImage) {
                    apply(toggleZoom(view, last.x - g.origin.x, last.y - g.origin.y, box()));
                } else {
                    dialog.close();
                }
                return;
            }
            if (g.view.scale === 1 && images.length > 1) {
                var dir = swipeDirection(last.x - g.start.x, last.y - g.start.y);
                if (dir) {
                    show(index + dir);
                }
            }
        }

        stage.addEventListener("pointerup", function (event) {
            endPointer(event, false);
        });
        stage.addEventListener("pointercancel", function (event) {
            endPointer(event, true);
        });

        return {
            open: function (i) {
                show(i);
                dialog.showModal();
                close.focus();
            }
        };
    }

    function bindAll(doc, win) {
        var roots = doc.querySelectorAll("[data-pdp-gallery]");
        for (var i = 0; i < roots.length; i++) {
            bind(roots[i], doc, win);
        }
    }

    return {
        bind: bind,
        bindAll: bindAll,
        stepIndex: stepIndex,
        clampView: clampView,
        zoomAt: zoomAt,
        toggleZoom: toggleZoom,
        swipeDirection: swipeDirection,
        pinchView: pinchView
    };
});
