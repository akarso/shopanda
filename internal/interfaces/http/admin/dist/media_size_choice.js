// media_size_choice.js — which stored size the storefront shows for an
// attached image (PR-1991). Auto (default) lets the browser pick from all
// stored sizes (srcset); a named size is that one file; Full size is the
// original upload. Stored as image_size next to the image.
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    "use strict";

    var AUTO = "auto";
    var FULL = "full";
    // The default presets (media.thumbnails); used when the picked file's own
    // sizes are not known, e.g. after reloading a saved form.
    var DEFAULT_SIZES = ["small", "medium", "large"];
    var ORDER = { small: 1, medium: 2, large: 3 };

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function normalize(value) {
        var v = String(value == null ? "" : value).trim().toLowerCase();
        return v || AUTO;
    }

    function label(name) {
        return name.charAt(0).toUpperCase() + name.slice(1).replace(/_/g, " ");
    }

    // sizesFromAsset lists the stored sizes of a media asset (WebP copies
    // left out), small to large, or the default presets when it has none.
    function sizesFromAsset(asset) {
        var thumbs = asset && asset.thumbnails ? asset.thumbnails : null;
        var names = [];
        if (thumbs) {
            Object.keys(thumbs).forEach(function (name) {
                if (name && !/_webp$/.test(name) && thumbs[name]) {
                    names.push(name);
                }
            });
        }
        if (!names.length) {
            return DEFAULT_SIZES.slice();
        }
        return names.sort(function (a, b) {
            var oa = ORDER[a] || 99;
            var ob = ORDER[b] || 99;
            return oa !== ob ? oa - ob : (a < b ? -1 : 1);
        });
    }

    function optionsHTML(current, sizes) {
        current = normalize(current);
        var names = sizes.slice();
        if (current !== AUTO && current !== FULL && names.indexOf(current) < 0) {
            names.push(current);
        }
        var html = '<option value="' + AUTO + '"' + (current === AUTO ? " selected" : "") + '>Auto (best size for the screen)</option>';
        names.forEach(function (name) {
            html += '<option value="' + esc(name) + '"' + (current === name ? " selected" : "") + ">" + esc(label(name)) + "</option>";
        });
        html += '<option value="' + FULL + '"' + (current === FULL ? " selected" : "") + ">Full size (original file)</option>";
        return html;
    }

    // fieldHTML renders the size select (name="image_size").
    function fieldHTML(id, current, sizes) {
        return '<label class="media-size-choice">Size shown in the store' +
            '<select id="' + esc(id) + '" name="image_size">' + optionsHTML(current, sizes || DEFAULT_SIZES) + "</select>" +
            "</label>";
    }

    // setSizes swaps the options for a newly picked file. The choice is kept
    // when that file has the size, otherwise it goes back to Auto.
    function setSizes(select, sizes) {
        var current = normalize(select.value);
        if (current !== AUTO && current !== FULL && sizes.indexOf(current) < 0) {
            current = AUTO;
        }
        select.innerHTML = optionsHTML(current, sizes);
        select.value = current;
    }

    var api = {
        AUTO: AUTO,
        FULL: FULL,
        DEFAULT_SIZES: DEFAULT_SIZES,
        normalize: normalize,
        sizesFromAsset: sizesFromAsset,
        optionsHTML: optionsHTML,
        fieldHTML: fieldHTML,
        setSizes: setSizes
    };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaMediaSizeChoice = api;
})(typeof window !== "undefined" ? window : globalThis);
