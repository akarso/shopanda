// product_gallery_field.js — extra product images for the storefront gallery
// (PR-1990). The featured image stays image_url; these follow it in order and
// are stored as attributes.gallery_images = [{asset_id, url}].
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    "use strict";

    var ATTR = "gallery_images";
    var MAX_IMAGES = 19; // plus the featured image = the storefront cap of 20

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // fromAttributes reads the stored list, dropping entries without a URL.
    function fromAttributes(attrs) {
        var raw = attrs && attrs[ATTR];
        if (!Array.isArray(raw)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < raw.length; i++) {
            var item = raw[i] || {};
            var url = typeof item.url === "string" ? item.url.trim() : "";
            if (!url) {
                continue;
            }
            out.push({ asset_id: typeof item.asset_id === "string" ? item.asset_id : "", url: url });
        }
        return out;
    }

    function itemsHTML(list) {
        if (!list.length) {
            return '<p>No extra images.</p>';
        }
        var html = '<ol class="product-gallery-field__list">';
        for (var i = 0; i < list.length; i++) {
            html += '<li class="product-gallery-field__item">' +
                '<img src="' + esc(list[i].url) + '" alt="Gallery image ' + (i + 1) + '">' +
                '<div class="media-field-actions">' +
                '<button type="button" class="secondary" data-gallery-move="-1" data-gallery-index="' + i + '"' + (i === 0 ? ' disabled' : '') + ' aria-label="Move image ' + (i + 1) + ' earlier">Earlier</button>' +
                '<button type="button" class="secondary" data-gallery-move="1" data-gallery-index="' + i + '"' + (i === list.length - 1 ? ' disabled' : '') + ' aria-label="Move image ' + (i + 1) + ' later">Later</button>' +
                '<button type="button" class="secondary" data-gallery-remove="' + i + '" aria-label="Remove image ' + (i + 1) + '">Remove</button>' +
                '</div>' +
                '</li>';
        }
        return html + '</ol>';
    }

    function sectionHTML(list) {
        return '' +
            '<section class="product-media-field product-gallery-field">' +
            '<h3>Gallery Images</h3>' +
            '<p class="admin-form-hint">Shown after the featured image on the product page, in this order.</p>' +
            '<div id="product-gallery-items">' + itemsHTML(list) + '</div>' +
            '<div class="media-field-actions">' +
            '<button type="button" id="add-product-gallery-image">Add From Library</button>' +
            '</div>' +
            '</section>';
    }

    // add appends the picked asset unless it is already in the list or full.
    function add(list, asset) {
        var url = asset && typeof asset.url === "string" ? asset.url.trim() : "";
        if (!url || list.length >= MAX_IMAGES) {
            return list;
        }
        for (var i = 0; i < list.length; i++) {
            if (list[i].url === url) {
                return list;
            }
        }
        return list.concat([{ asset_id: asset.id ? String(asset.id) : "", url: url }]);
    }

    function move(list, index, delta) {
        var to = index + delta;
        if (index < 0 || index >= list.length || to < 0 || to >= list.length) {
            return list;
        }
        var out = list.slice();
        var item = out[index];
        out[index] = out[to];
        out[to] = item;
        return out;
    }

    function remove(list, index) {
        if (index < 0 || index >= list.length) {
            return list;
        }
        return list.slice(0, index).concat(list.slice(index + 1));
    }

    // bind wires the section rendered by sectionHTML. deps.openPicker(onSelect)
    // opens the media library. state() returns {list, dirty}; dirty is true
    // once the list was loaded non-empty or changed, so the form only sends
    // gallery_images when it has something to keep or to clear.
    function bind(doc, initial, deps) {
        var list = initial.slice();
        var dirty = list.length > 0;
        var host = doc.getElementById("product-gallery-items");
        var addBtn = doc.getElementById("add-product-gallery-image");
        if (!host || !addBtn) {
            return null;
        }

        function update(next) {
            if (next !== list) {
                list = next;
                dirty = true;
                host.innerHTML = itemsHTML(list);
            }
        }

        addBtn.addEventListener("click", function () {
            deps.openPicker(function (asset) {
                update(add(list, asset));
            });
        });
        host.addEventListener("click", function (event) {
            var target = event.target;
            if (!target || !target.getAttribute) {
                return;
            }
            var removeAt = target.getAttribute("data-gallery-remove");
            if (removeAt !== null) {
                update(remove(list, parseInt(removeAt, 10)));
                return;
            }
            var delta = target.getAttribute("data-gallery-move");
            if (delta !== null) {
                update(move(list, parseInt(target.getAttribute("data-gallery-index"), 10), parseInt(delta, 10)));
            }
        });
        return {
            state: function () {
                return { list: list.slice(), dirty: dirty };
            }
        };
    }

    var api = {
        ATTR: ATTR,
        fromAttributes: fromAttributes,
        sectionHTML: sectionHTML,
        itemsHTML: itemsHTML,
        add: add,
        move: move,
        remove: remove,
        bind: bind
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaProductGalleryField = api;
})(typeof window !== "undefined" ? window : globalThis);
